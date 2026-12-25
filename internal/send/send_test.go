package send_test

import (
	"context"
	"crypto"
	"crypto/mldsa"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"net"
	"slices"
	"strings"
	"testing"
	"time"

	bankv1 "github.com/magntre/bank-feed-akahu/gen/magntre/bank/v1"
	"github.com/magntre/bank-feed-akahu/internal/fakeaccounting"
	"github.com/magntre/bank-feed-akahu/internal/feed"
	"github.com/magntre/bank-feed-akahu/internal/money"
	"github.com/magntre/bank-feed-akahu/internal/platform"
	"github.com/magntre/bank-feed-akahu/internal/send"
	platformv1 "github.com/magntre/core/gen/magntre/platform/v1"
	"github.com/magntre/core/tlsprofile"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"google.golang.org/grpc/test/bufconn"
	"google.golang.org/protobuf/proto"
)

const bankAccount = "00000000-0000-4000-8000-000000000001"

var now = time.Date(2026, 3, 10, 12, 0, 0, 0, time.UTC)

type core struct{}

func (core) Mint(_ context.Context, request *platformv1.MintRequest, _ ...grpc.CallOption) (*platformv1.MintResponse, error) {
	token := fmt.Sprintf("%s %s %s", request.Target, request.Tenant, strings.Join(request.Methods, ","))
	return &platformv1.MintResponse{Token: token, ExpiresIn: 60}, nil
}

type waits struct {
	delays []time.Duration
	ended  error
}

func (w *waits) Wait(_ context.Context, delay time.Duration) error {
	w.delays = append(w.delays, delay)
	return w.ended
}

func certificates(t *testing.T) (tls.Certificate, *x509.CertPool) {
	t.Helper()
	newKey := func() crypto.Signer {
		key, err := mldsa.GenerateKey(mldsa.MLDSA87())
		if err != nil {
			t.Fatal(err)
		}
		return key
	}
	certify := func(template, parent *x509.Certificate, key, signer crypto.Signer) *x509.Certificate {
		template.NotBefore, template.NotAfter = time.Now().Add(-time.Hour), time.Now().Add(time.Hour)
		if parent == nil {
			parent = template
		}
		der, err := x509.CreateCertificate(rand.Reader, template, parent, key.Public(), signer)
		if err != nil {
			t.Fatal(err)
		}
		parsed, err := x509.ParseCertificate(der)
		if err != nil {
			t.Fatal(err)
		}
		return parsed
	}
	authorityKey, key := newKey(), newKey()
	authority := certify(&x509.Certificate{IsCA: true, BasicConstraintsValid: true}, nil, authorityKey, authorityKey)
	leaf := certify(&x509.Certificate{DNSNames: []string{"localhost"}, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}},
		authority, key, authorityKey)
	pool := x509.NewCertPool()
	pool.AddCert(authority)
	return tls.Certificate{Certificate: [][]byte{leaf.Raw}, PrivateKey: key}, pool
}

type accounting struct {
	stand    *fakeaccounting.Server
	sender   send.Sender
	waits    *waits
	requests []*bankv1.ImportLinesRequest
	failures []codes.Code
	accepted int
	trailer  metadata.MD
}

func start(t *testing.T) *accounting {
	t.Helper()
	built := &accounting{waits: &waits{}}
	caller := func(ctx context.Context) (string, string, error) {
		sent, _ := metadata.FromIncomingContext(ctx)
		parts := strings.Split(strings.Join(sent.Get("authorization"), ""), " ")
		if len(parts) != 4 || parts[0] != "Bearer" || parts[1] != "accounting" ||
			parts[3] != bankv1.BankService_ImportLines_FullMethodName {
			return "", "", status.Error(codes.Unauthenticated, "no token")
		}
		return "feed", parts[2], nil
	}
	built.stand = fakeaccounting.New(func() time.Time { return now }, caller,
		fakeaccounting.Account{Tenant: "tenant", ID: bankAccount, Currency: "NZD", BoundTo: "feed"})

	certificate, roots := certificates(t)
	settings, err := tlsprofile.Server(certificate, roots)
	if err != nil {
		t.Fatal(err)
	}
	listener := bufconn.Listen(1 << 20)
	server := grpc.NewServer(grpc.Creds(credentials.NewTLS(settings)), grpc.UnaryInterceptor(
		func(ctx context.Context, request any, _ *grpc.UnaryServerInfo, handle grpc.UnaryHandler) (any, error) {
			built.requests = append(built.requests, request.(*bankv1.ImportLinesRequest))
			if len(built.failures) > 0 && len(built.requests) > built.accepted {
				code := built.failures[0]
				built.failures = built.failures[1:]
				if err := grpc.SetTrailer(ctx, built.trailer); err != nil {
					return nil, err
				}
				return nil, status.Error(code, "private words of the server")
			}
			return handle(ctx, request)
		}))
	bankv1.RegisterBankServiceServer(server, built.stand)
	go func() { _ = server.Serve(listener) }()
	t.Cleanup(server.Stop)

	secret, err := platform.WithSecret(strings.Repeat("s", 43))
	if err != nil {
		t.Fatal(err)
	}
	connection, err := platform.DialTarget("localhost:443", roots, secret,
		grpc.WithContextDialer(func(ctx context.Context, _ string) (net.Conn, error) { return listener.DialContext(ctx) }),
		grpc.WithNoProxy())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = connection.Close() })
	built.sender = send.NewSender(bankv1.NewBankServiceClient(connection),
		platform.NewMinter(core{}, platform.SystemClock{}), built.waits)
	return built
}

var destination = send.Destination{Tenant: "tenant", BankAccount: bankAccount}

func statement() feed.Statement {
	balance := money.Amount(25000)
	return feed.Statement{
		From: "2026-03-01", To: "2026-03-10",
		Lines: []feed.Line{
			{ID: "a", PreviousID: "old", Date: "2026-03-02", Amount: -450, Description: "Invented cafe"},
			{ID: "none", Date: "2026-03-02"},
		},
		Pending: []feed.Line{{Date: "2026-03-10", Amount: -6000, Description: "Invented fuel"}, {Date: "2026-03-10"}},
		Balance: &balance,
	}
}

func TestAStatementArrives(t *testing.T) {
	built := start(t)

	result, err := built.sender.Send(t.Context(), destination, statement(), now)

	if err != nil || result != (send.Result{Added: 1, LeftOut: 1}) {
		t.Fatalf("%+v, %v", result, err)
	}
	nzd := func(amount string) *bankv1.Money { return &bankv1.Money{Amount: amount, Currency: "NZD"} }
	old := "old"
	want := &bankv1.ImportLinesRequest{
		BankAccountId: bankAccount, FromDate: "2026-03-01", ToDate: "2026-03-10", PulledAt: "2026-03-10T12:00:00Z",
		Lines: []*bankv1.Line{{Id: "a", PreviousId: &old, Date: "2026-03-02", Amount: nzd("-450"), Description: "Invented cafe"}},
		Pending: &bankv1.PendingLines{Lines: []*bankv1.PendingLine{
			{Date: "2026-03-10", Amount: nzd("-6000"), Description: "Invented fuel"}}},
		Balance: &bankv1.Balance{Amount: nzd("25000"), AsOf: "2026-03-10T12:00:00Z"},
	}
	if !proto.Equal(built.requests[0], want) || built.stand.Pending(bankAccount) != 1 {
		t.Errorf("sent %v", built.requests[0])
	}
}

func TestNoPendingLineNowRemovesTheStoredOnes(t *testing.T) {
	built := start(t)
	read := statement()
	read.Pending, read.Balance = nil, nil

	_, err := built.sender.Send(t.Context(), destination, read, now)

	request := built.requests[0]
	if err != nil || request.Pending == nil || request.Balance != nil {
		t.Errorf("sent %v, %v", request, err)
	}
}

func large() feed.Statement {
	read := feed.Statement{From: "2026-03-01", To: "2026-03-10"}
	for i := range 1500 {
		date := fmt.Sprintf("2026-03-%02d", 1+i/500)
		read.Lines = append(read.Lines, feed.Line{ID: fmt.Sprint(i), Date: date, Amount: 1})
	}
	return read
}

func TestALargeStatementGoesInPartsAndTheCountsAdd(t *testing.T) {
	built := start(t)

	result, err := built.sender.Send(t.Context(), destination, large(), now)

	if err != nil || result.Added != 1500 || len(built.requests) != 2 ||
		built.requests[0].Pending != nil || built.requests[1].Pending == nil {
		t.Errorf("%+v in %d requests, %v", result, len(built.requests), err)
	}
}

func TestARefusedLaterPartLeavesWhatWasAccepted(t *testing.T) {
	built := start(t)
	built.accepted, built.failures = 1, []codes.Code{codes.FailedPrecondition}

	result, err := built.sender.Send(t.Context(), destination, large(), now)

	if result.Added != 1000 || len(built.stand.Lines(bankAccount)) != 1000 ||
		err == nil || !strings.HasPrefix(err.Error(), "sending 2026-03-03 to 2026-03-10: ") {
		t.Errorf("%+v, %v", result, err)
	}
}

func TestWhatIsSentAgain(t *testing.T) {
	built := start(t)
	built.failures = []codes.Code{codes.Unavailable, codes.Aborted, codes.Internal}

	_, err := built.sender.Send(t.Context(), destination, statement(), now)

	want := []time.Duration{2 * time.Second, 4 * time.Second, 8 * time.Second}
	if err != nil || len(built.requests) != 4 || !slices.Equal(built.waits.delays, want) {
		t.Errorf("%d requests after %v, %v", len(built.requests), built.waits.delays, err)
	}
}

func TestItGivesUp(t *testing.T) {
	built := start(t)
	built.failures = slices.Repeat([]codes.Code{codes.Unavailable}, 4)

	_, err := built.sender.Send(t.Context(), destination, statement(), now)

	if len(built.requests) != 4 || err == nil || strings.Contains(err.Error(), "private words") {
		t.Errorf("%d requests, %v", len(built.requests), err)
	}
}

func TestARefusalIsNotSentAgainAndSaysWhere(t *testing.T) {
	built := start(t)
	read := statement()
	read.Lines[0].Date = "2026-02-01"

	_, err := built.sender.Send(t.Context(), destination, read, now)

	var refusal *send.Refusal
	want := send.Refusal{Code: codes.InvalidArgument, Reason: "BAD_LINE", Line: "0", Field: "date"}
	if !errors.As(err, &refusal) || *refusal != want || len(built.requests) != 1 {
		t.Fatalf("%d requests, %v", len(built.requests), err)
	}
	if text := err.Error(); text != "sending 2026-03-01 to 2026-03-10: accounting answered InvalidArgument BAD_LINE at line 0 in date" {
		t.Error(text)
	}
}

func TestWhichStatusesAreSentAgain(t *testing.T) {
	for code, requests := range map[codes.Code]int{
		codes.DeadlineExceeded: 2, codes.Unauthenticated: 1, codes.PermissionDenied: 1, codes.ResourceExhausted: 1,
	} {
		built := start(t)
		built.failures = []codes.Code{code}

		_, _ = built.sender.Send(t.Context(), destination, statement(), now)

		if len(built.requests) != requests {
			t.Errorf("%v: %d requests", code, len(built.requests))
		}
	}
}

func TestOnlyNamesAreTakenFromATrailer(t *testing.T) {
	built := start(t)
	built.failures = []codes.Code{codes.PermissionDenied}
	built.trailer = metadata.Pairs("magntre-refusal", "a value of 12.50", "magntre-line", strings.Repeat("1", 65),
		"magntre-token-reason", "RESTRICTED")

	_, err := built.sender.Send(t.Context(), destination, statement(), now)

	var refusal *send.Refusal
	if !errors.As(err, &refusal) || *refusal != (send.Refusal{Code: codes.PermissionDenied, Reason: "RESTRICTED"}) {
		t.Errorf("%v", err)
	}
}

type noToken struct{ t *testing.T }

func (n noToken) Token(ctx context.Context, _ platform.Request) (platform.Token, error) {
	if _, bounded := ctx.Deadline(); !bounded {
		n.t.Error("a token is waited for without a limit")
	}
	return platform.Token{}, context.DeadlineExceeded
}

func TestNoTokenNoCall(t *testing.T) {
	sender := send.NewSender(nil, noToken{t}, &waits{})

	_, err := sender.Send(context.Background(), destination, statement(), now)

	if !errors.Is(err, context.DeadlineExceeded) {
		t.Error(err)
	}
}

type answering func(context.Context) (*bankv1.ImportLinesResponse, error)

func (a answering) ImportLines(ctx context.Context, _ *bankv1.ImportLinesRequest, _ ...grpc.CallOption) (*bankv1.ImportLinesResponse, error) {
	return a(ctx)
}

func senderTo(accounting answering, waiter *waits) send.Sender {
	return send.NewSender(accounting, platform.NewMinter(core{}, platform.SystemClock{}), waiter)
}

func TestEveryCountIsAddedUpAndEveryCallHasALimit(t *testing.T) {
	sender := senderTo(func(ctx context.Context) (*bankv1.ImportLinesResponse, error) {
		if _, bounded := ctx.Deadline(); !bounded {
			t.Error("a call has no limit")
		}
		return &bankv1.ImportLinesResponse{Added: 1, Known: 2, Changed: 3, Held: 4, BeforeStart: 5, Gone: 6}, nil
	}, &waits{})

	result, err := sender.Send(context.Background(), destination, large(), now)

	want := send.Result{Added: 2, Known: 4, Changed: 6, Held: 8, BeforeStart: 10, Gone: 12}
	if err != nil || result != want {
		t.Errorf("%+v, %v", result, err)
	}
}

func TestARunThatEndsIsNotReportedAsAnAnswer(t *testing.T) {
	ctx, end := context.WithCancel(t.Context())
	sender := senderTo(func(context.Context) (*bankv1.ImportLinesResponse, error) {
		end()
		return nil, status.Error(codes.Canceled, "canceled")
	}, &waits{})

	_, err := sender.Send(ctx, destination, statement(), now)

	var refusal *send.Refusal
	if !errors.Is(err, context.Canceled) || errors.As(err, &refusal) {
		t.Error(err)
	}
}

func TestARunThatEndsWhileWaitingCallsNoMore(t *testing.T) {
	calls := 0
	sender := senderTo(func(context.Context) (*bankv1.ImportLinesResponse, error) {
		calls++
		return nil, status.Error(codes.Unavailable, "away")
	}, &waits{ended: context.Canceled})

	_, err := sender.Send(t.Context(), destination, statement(), now)

	var refusal *send.Refusal
	if calls != 1 || !errors.Is(err, context.Canceled) || !errors.As(err, &refusal) ||
		strings.Contains(err.Error(), "accounting tenant") {
		t.Errorf("%d calls, %v", calls, err)
	}
}
