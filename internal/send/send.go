package send

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	bankv1 "github.com/magntre/bank-feed-akahu/gen/magntre/bank/v1"
	"github.com/magntre/bank-feed-akahu/internal/feed"
	"github.com/magntre/bank-feed-akahu/internal/money"
	"github.com/magntre/bank-feed-akahu/internal/platform"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
)

const Target = "accounting"

const (
	currency    = "NZD"
	callTimeout = 30 * time.Second
	attempts    = 4
	firstWait   = 2 * time.Second
)

type accounting interface {
	ImportLines(ctx context.Context, in *bankv1.ImportLinesRequest, options ...grpc.CallOption) (*bankv1.ImportLinesResponse, error)
}

type minter interface {
	Token(ctx context.Context, request platform.Request) (platform.Token, error)
}

type waiter interface {
	Wait(ctx context.Context, delay time.Duration) error
}

type Sender struct {
	accounting accounting
	tokens     minter
	waiter     waiter
}

func NewSender(accounting accounting, tokens minter, waiter waiter) Sender {
	return Sender{accounting: accounting, tokens: tokens, waiter: waiter}
}

type Destination struct {
	Tenant      string
	BankAccount string
}

type Result struct {
	Added       uint32
	Known       uint32
	Changed     uint32
	Held        uint32
	BeforeStart uint32
	Gone        uint32
	LeftOut     int
}

func (s Sender) Send(ctx context.Context, to Destination, statement feed.Statement, pulledAt time.Time) (Result, error) {
	parts, err := feed.Parts(statement)
	if err != nil {
		return Result{}, err
	}
	var result Result
	for i, part := range parts {
		request := requestFor(to, part, pulledAt)
		if i == len(parts)-1 {
			request.Pending = pendingOf(part)
		}
		answer, err := s.call(ctx, to.Tenant, request)
		if err != nil {
			return result, fmt.Errorf("sending %s to %s: %w", part.From, part.To, err)
		}
		result.Added += answer.GetAdded()
		result.Known += answer.GetKnown()
		result.Changed += answer.GetChanged()
		result.Held += answer.GetHeld()
		result.BeforeStart += answer.GetBeforeStart()
		result.Gone += answer.GetGone()
	}
	result.LeftOut = len(statement.Pending) - len(parts[len(parts)-1].Pending)
	return result, nil
}

func requestFor(to Destination, part feed.Statement, pulledAt time.Time) *bankv1.ImportLinesRequest {
	at := pulledAt.UTC().Format(time.RFC3339Nano)
	request := &bankv1.ImportLinesRequest{
		BankAccountId: to.BankAccount, FromDate: part.From, ToDate: part.To, PulledAt: at,
	}
	for _, line := range part.Lines {
		sent := &bankv1.Line{Id: line.ID, Date: line.Date, Amount: amountOf(line.Amount), Description: line.Description}
		if line.PreviousID != "" {
			sent.PreviousId = new(line.PreviousID)
		}
		request.Lines = append(request.Lines, sent)
	}
	if part.Balance != nil {
		request.Balance = &bankv1.Balance{Amount: amountOf(*part.Balance), AsOf: at}
	}
	return request
}

func pendingOf(part feed.Statement) *bankv1.PendingLines {
	pending := &bankv1.PendingLines{}
	for _, line := range part.Pending {
		pending.Lines = append(pending.Lines,
			&bankv1.PendingLine{Date: line.Date, Amount: amountOf(line.Amount), Description: line.Description})
	}
	return pending
}

func amountOf(amount money.Amount) *bankv1.Money {
	return &bankv1.Money{Amount: strconv.FormatInt(int64(amount), 10), Currency: currency}
}

func (s Sender) call(ctx context.Context, tenant string, request *bankv1.ImportLinesRequest) (*bankv1.ImportLinesResponse, error) {
	wait := firstWait
	for attempt := 1; ; attempt++ {
		token, err := s.token(ctx, tenant)
		if err != nil {
			return nil, err
		}
		var trailer metadata.MD
		bounded, cancel := context.WithTimeout(ctx, callTimeout)
		answer, err := s.accounting.ImportLines(bounded, request, platform.Bearer(token), grpc.Trailer(&trailer))
		cancel()
		if err == nil {
			return answer, nil
		}
		if ended := ctx.Err(); ended != nil {
			return nil, ended
		}
		if attempt == attempts || !sentAgain(status.Code(err)) {
			return nil, refusalOf(err, trailer)
		}
		if ended := s.waiter.Wait(ctx, wait); ended != nil {
			return nil, errors.Join(refusalOf(err, trailer), ended)
		}
		wait *= 2
	}
}

func (s Sender) token(ctx context.Context, tenant string) (platform.Token, error) {
	bounded, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	return s.tokens.Token(bounded, platform.Request{
		Target: Target, Tenant: tenant, Methods: []string{bankv1.BankService_ImportLines_FullMethodName},
	})
}

func sentAgain(code codes.Code) bool {
	return code == codes.Aborted || code == codes.Unavailable || code == codes.Internal || code == codes.DeadlineExceeded
}

type Refusal struct {
	Code   codes.Code
	Reason string
	Line   string
	Field  string
}

func (r *Refusal) Error() string {
	text := "accounting answered " + r.Code.String()
	if r.Reason != "" {
		text += " " + r.Reason
	}
	if r.Line != "" {
		text += " at line " + r.Line
	}
	if r.Field != "" {
		text += " in " + r.Field
	}
	return text
}

func refusalOf(err error, trailer metadata.MD) *Refusal {
	named := func(key string) string {
		values := trailer.Get(key)
		if len(values) == 0 || len(values[0]) > 64 || strings.ContainsFunc(values[0], outsideAName) {
			return ""
		}
		return values[0]
	}
	reason := named("magntre-refusal")
	if reason == "" {
		reason = named("magntre-token-reason")
	}
	return &Refusal{Code: status.Code(err), Reason: reason, Line: named("magntre-line"), Field: named("magntre-field")}
}

func outsideAName(r rune) bool {
	return !(r == '_' || r == '-' || r >= '0' && r <= '9' || r >= 'A' && r <= 'Z' || r >= 'a' && r <= 'z')
}
