package fakeaccounting

import (
	"cmp"
	"context"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	bankv1 "github.com/magntre/bank-feed-akahu/gen/magntre/bank/v1"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
)

const (
	maxLines       = 1000
	maxPending     = 500
	maxID          = 128
	maxDescription = 500
	clockSkew      = 5 * time.Minute
	firstDate      = "1900-01-01"
)

var (
	amountText = regexp.MustCompile(`^-?(0|[1-9][0-9]*)$`)
	timeText   = regexp.MustCompile(`^\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d(\.\d{1,9})?(Z|[+-]\d\d:\d\d)$`)
)

type Account struct {
	Tenant   string
	ID       string
	Currency string
	BoundTo  string
}

type Line struct {
	Date        string
	Amount      string
	Description string
	Gone        bool
	ids         map[string]bool
}

type book struct {
	lines    []*Line
	pulledAt time.Time
	pending  int
}

type Caller func(ctx context.Context) (subject, tenant string, err error)

type Server struct {
	bankv1.UnimplementedBankServiceServer
	now      func() time.Time
	caller   Caller
	accounts []Account
	mutex    sync.Mutex
	books    map[string]*book
}

func New(now func() time.Time, caller Caller, accounts ...Account) *Server {
	return &Server{now: now, caller: caller, accounts: accounts, books: map[string]*book{}}
}

func (s *Server) Lines(account string) []Line {
	s.mutex.Lock()
	defer s.mutex.Unlock()
	var lines []Line
	for _, line := range s.bookOf(account).lines {
		lines = append(lines, *line)
	}
	return lines
}

func (s *Server) Pending(account string) int {
	s.mutex.Lock()
	defer s.mutex.Unlock()
	return s.bookOf(account).pending
}

func (s *Server) bookOf(account string) *book {
	if s.books[account] == nil {
		s.books[account] = &book{}
	}
	return s.books[account]
}

type refusal struct {
	code   codes.Code
	reason string
	line   int
	field  string
}

func refuse(code codes.Code, reason string) *refusal {
	return &refusal{code: code, reason: reason, line: -1}
}

func (r *refusal) at(line int, field string) *refusal {
	r.line, r.field = line, field
	return r
}

func (r *refusal) send(ctx context.Context) error {
	trailer := metadata.Pairs("magntre-refusal", r.reason)
	if r.line >= 0 {
		trailer.Set("magntre-line", strconv.Itoa(r.line))
	}
	if r.field != "" {
		trailer.Set("magntre-field", r.field)
	}
	if err := grpc.SetTrailer(ctx, trailer); err != nil {
		return err
	}
	return status.Error(r.code, "refused")
}

func (s *Server) ImportLines(ctx context.Context, request *bankv1.ImportLinesRequest) (*bankv1.ImportLinesResponse, error) {
	subject, tenant, err := s.caller(ctx)
	if err != nil {
		return nil, err
	}
	s.mutex.Lock()
	defer s.mutex.Unlock()
	pulledAt, refused := s.check(subject, tenant, request)
	if refused != nil {
		return nil, refused.send(ctx)
	}
	return s.store(subject, pulledAt, request), nil
}

func (s *Server) check(subject, tenant string, request *bankv1.ImportLinesRequest) (time.Time, *refusal) {
	invalid := func(reason string) *refusal { return refuse(codes.InvalidArgument, reason) }
	pulledAt, isTime := parseTime(request.GetPulledAt())
	from, to := request.GetFromDate(), request.GetToDate()
	switch {
	case !isDate(from) || !isDate(to) || from > to || !isTime:
		return pulledAt, invalid("BAD_REQUEST")
	case len(request.GetLines()) > maxLines:
		return pulledAt, invalid("TOO_MANY_LINES")
	case len(request.GetPending().GetLines()) > maxPending:
		return pulledAt, invalid("TOO_MANY_PENDING")
	}
	account, found := s.account(tenant, request.GetBankAccountId())
	switch {
	case !found:
		return pulledAt, refuse(codes.NotFound, "UNKNOWN_ACCOUNT")
	case account.BoundTo != subject:
		return pulledAt, refuse(codes.FailedPrecondition, "NOT_BOUND")
	}
	if refused := s.checkLines(account.Currency, request); refused != nil {
		return pulledAt, refused
	}
	switch {
	case pulledAt.After(s.now().Add(clockSkew)):
		return pulledAt, refuse(codes.FailedPrecondition, "CLOCK_AHEAD")
	case pulledAt.Before(s.bookOf(account.ID).pulledAt):
		return pulledAt, refuse(codes.FailedPrecondition, "STALE_PULL")
	}
	return pulledAt, nil
}

func (s *Server) account(tenant, id string) (Account, bool) {
	for _, account := range s.accounts {
		if account.Tenant == tenant && account.ID == id {
			return account, true
		}
	}
	return Account{}, false
}

func (s *Server) checkLines(currency string, request *bankv1.ImportLinesRequest) *refusal {
	wrongCurrency := func() *refusal { return refuse(codes.FailedPrecondition, "CURRENCY_MISMATCH") }
	seen := map[string]bool{}
	for i, line := range request.GetLines() {
		bad := func(field string) *refusal { return refuse(codes.InvalidArgument, "BAD_LINE").at(i, field) }
		switch {
		case !isID(line.GetId()):
			return bad("id")
		case line.GetPreviousId() != "" && !isID(line.GetPreviousId()):
			return bad("previous_id")
		case !isDate(line.GetDate()) || line.GetDate() < request.GetFromDate() || line.GetDate() > request.GetToDate():
			return bad("date")
		case !isAmount(line.GetAmount().GetAmount()) || isZero(line.GetAmount().GetAmount()):
			return bad("amount")
		case !isDescription(line.GetDescription()):
			return bad("description")
		case line.GetAmount().GetCurrency() != currency:
			return wrongCurrency().at(i, "currency")
		case seen[line.GetId()]:
			return refuse(codes.InvalidArgument, "SAME_ID_TWICE").at(i, "id")
		}
		seen[line.GetId()] = true
	}
	for i, line := range request.GetPending().GetLines() {
		bad := func(field string) *refusal { return refuse(codes.InvalidArgument, "BAD_PENDING_LINE").at(i, field) }
		switch {
		case !isDate(line.GetDate()):
			return bad("date")
		case !isAmount(line.GetAmount().GetAmount()):
			return bad("amount")
		case !isDescription(line.GetDescription()):
			return bad("description")
		case line.GetAmount().GetCurrency() != currency:
			return wrongCurrency().at(i, "currency")
		}
	}
	balance := request.GetBalance()
	if balance == nil {
		return nil
	}
	bad := func(field string) *refusal {
		refused := refuse(codes.InvalidArgument, "BAD_BALANCE")
		refused.field = field
		return refused
	}
	asOf, isTime := parseTime(balance.GetAsOf())
	switch {
	case !isAmount(balance.GetAmount().GetAmount()):
		return bad("amount")
	case !isTime || asOf.After(s.now().Add(clockSkew)):
		return bad("as_of")
	case balance.GetAmount().GetCurrency() != currency:
		refused := wrongCurrency()
		refused.field = "currency"
		return refused
	}
	return nil
}

func (s *Server) store(subject string, pulledAt time.Time, request *bankv1.ImportLinesRequest) *bankv1.ImportLinesResponse {
	book := s.bookOf(request.GetBankAccountId())
	book.pulledAt = pulledAt
	if request.GetPending() != nil {
		book.pending = len(request.GetPending().GetLines())
	}
	response := &bankv1.ImportLinesResponse{}
	kept := map[*Line]bool{}
	keep := func(line *Line, sent *bankv1.Line) {
		switch {
		case kept[line]:
			response.Known++
			return
		case line.Date == sent.GetDate() && line.Amount == sent.GetAmount().GetAmount() &&
			line.Description == sent.GetDescription():
			response.Known++
		default:
			response.Changed++
		}
		line.Date, line.Amount, line.Description = sent.GetDate(), sent.GetAmount().GetAmount(), sent.GetDescription()
		line.Gone, kept[line] = false, true
	}
	var unknown []*bankv1.Line
	for _, sent := range inDateOrder(request.GetLines()) {
		if line := book.find(subject + " " + sent.GetId()); line != nil {
			keep(line, sent)
		} else {
			unknown = append(unknown, sent)
		}
	}
	for _, sent := range unknown {
		var line *Line
		if sent.GetPreviousId() != "" {
			line = book.find(subject + " " + sent.GetPreviousId())
		}
		if line == nil || kept[line] {
			line = &Line{Date: sent.GetDate(), Amount: sent.GetAmount().GetAmount(),
				Description: sent.GetDescription(), ids: map[string]bool{}}
			book.lines = append(book.lines, line)
			kept[line] = true
			response.Added++
		} else {
			keep(line, sent)
		}
		line.ids[subject+" "+sent.GetId()] = true
	}
	for _, line := range book.lines {
		if !line.Gone && !kept[line] && line.Date >= request.GetFromDate() && line.Date <= request.GetToDate() {
			line.Gone = true
			response.Gone++
		}
	}
	return response
}

func inDateOrder(lines []*bankv1.Line) []*bankv1.Line {
	return slices.SortedFunc(slices.Values(lines), func(a, b *bankv1.Line) int {
		return cmp.Or(strings.Compare(a.GetDate(), b.GetDate()), strings.Compare(a.GetId(), b.GetId()))
	})
}

func (b *book) find(id string) *Line {
	for _, line := range b.lines {
		if line.ids[id] {
			return line
		}
	}
	return nil
}

func isDate(text string) bool {
	_, err := time.Parse(time.DateOnly, text)
	return err == nil && text >= firstDate
}

func parseTime(text string) (time.Time, bool) {
	parsed, err := time.Parse(time.RFC3339, text)
	return parsed, err == nil && timeText.MatchString(text) && isDate(text[:len(time.DateOnly)])
}

func isAmount(text string) bool {
	_, err := strconv.ParseInt(text, 10, 64)
	return err == nil && amountText.MatchString(text)
}

func isZero(amount string) bool { return strings.Trim(amount, "-0") == "" }

func isID(text string) bool {
	return text != "" && len(text) <= maxID && !strings.ContainsFunc(text, func(r rune) bool { return r < ' ' || r > '~' })
}

func isDescription(text string) bool {
	return utf8.RuneCountInString(text) <= maxDescription && !strings.ContainsFunc(text, unicode.IsControl)
}
