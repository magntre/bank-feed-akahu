package fakeaccounting_test

import (
	"context"
	"net"
	"strconv"
	"strings"
	"testing"
	"time"

	bankv1 "github.com/magntre/bank-feed-akahu/gen/magntre/bank/v1"
	"github.com/magntre/bank-feed-akahu/internal/fakeaccounting"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"google.golang.org/grpc/test/bufconn"
	"google.golang.org/protobuf/proto"
)

const bankAccount = "00000000-0000-4000-8000-000000000001"

var now = time.Date(2026, 3, 10, 12, 0, 0, 0, time.UTC)

func serve(t *testing.T, subject string) (bankv1.BankServiceClient, *fakeaccounting.Server) {
	t.Helper()
	caller := func(context.Context) (string, string, error) { return subject, "tenant", nil }
	stand := fakeaccounting.New(func() time.Time { return now }, caller,
		fakeaccounting.Account{Tenant: "tenant", ID: bankAccount, Currency: "NZD", BoundTo: "feed"},
		fakeaccounting.Account{Tenant: "other", ID: "00000000-0000-4000-8000-000000000002", Currency: "NZD", BoundTo: "feed"})
	listener := bufconn.Listen(1 << 16)
	server := grpc.NewServer()
	bankv1.RegisterBankServiceServer(server, stand)
	go func() { _ = server.Serve(listener) }()
	t.Cleanup(server.Stop)
	connection, err := grpc.NewClient("passthrough:///stand-in", grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithContextDialer(func(ctx context.Context, _ string) (net.Conn, error) { return listener.DialContext(ctx) }))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = connection.Close() })
	return bankv1.NewBankServiceClient(connection), stand
}

func nzd(amount string) *bankv1.Money { return &bankv1.Money{Amount: amount, Currency: "NZD"} }

func line(id, date, amount string) *bankv1.Line {
	return &bankv1.Line{Id: id, Date: date, Amount: nzd(amount), Description: "invented"}
}

func valid() *bankv1.ImportLinesRequest {
	return &bankv1.ImportLinesRequest{
		BankAccountId: bankAccount, FromDate: "2026-03-01", ToDate: "2026-03-10", PulledAt: "2026-03-10T12:00:00Z",
		Lines:   []*bankv1.Line{line("a", "2026-03-02", "-450"), line("b", "2026-03-03", "1000")},
		Pending: &bankv1.PendingLines{Lines: []*bankv1.PendingLine{{Date: "2026-03-10", Amount: nzd("0")}}},
		Balance: &bankv1.Balance{Amount: nzd("0"), AsOf: "2026-03-10T12:00:00+13:00"},
	}
}

func TestEveryRefusal(t *testing.T) {
	many := func(count int) (lines []*bankv1.Line) {
		for i := range count {
			lines = append(lines, line(strconv.Itoa(i), "2026-03-02", "1"))
		}
		return lines
	}
	type change = func(*bankv1.ImportLinesRequest)
	cases := map[string]struct {
		change      change
		code        codes.Code
		reason      string
		line, field string
	}{
		"no date":          {func(r *bankv1.ImportLinesRequest) { r.FromDate = "" }, codes.InvalidArgument, "BAD_REQUEST", "", ""},
		"backwards":        {func(r *bankv1.ImportLinesRequest) { r.ToDate = "2026-02-01" }, codes.InvalidArgument, "BAD_REQUEST", "", ""},
		"too early":        {func(r *bankv1.ImportLinesRequest) { r.FromDate = "1899-12-31" }, codes.InvalidArgument, "BAD_REQUEST", "", ""},
		"no time":          {func(r *bankv1.ImportLinesRequest) { r.PulledAt = "2026-03-10 12:00:00" }, codes.InvalidArgument, "BAD_REQUEST", "", ""},
		"too many lines":   {func(r *bankv1.ImportLinesRequest) { r.Lines = many(1001) }, codes.InvalidArgument, "TOO_MANY_LINES", "", ""},
		"too many pending": {func(r *bankv1.ImportLinesRequest) { r.Pending.Lines = make([]*bankv1.PendingLine, 501) }, codes.InvalidArgument, "TOO_MANY_PENDING", "", ""},
		"over 4 MiB":       {func(r *bankv1.ImportLinesRequest) { r.BankAccountId = strings.Repeat("x", 5<<20) }, codes.ResourceExhausted, "", "", ""},
		"unknown account":  {func(r *bankv1.ImportLinesRequest) { r.BankAccountId = "example" }, codes.NotFound, "UNKNOWN_ACCOUNT", "", ""},
		"another tenant's": {func(r *bankv1.ImportLinesRequest) { r.BankAccountId = "00000000-0000-4000-8000-000000000002" }, codes.NotFound, "UNKNOWN_ACCOUNT", "", ""},
		"id":               {func(r *bankv1.ImportLinesRequest) { r.Lines[1].Id = "é" }, codes.InvalidArgument, "BAD_LINE", "1", "id"},
		"previous id":      {func(r *bankv1.ImportLinesRequest) { r.Lines[0].PreviousId = proto.String("\n") }, codes.InvalidArgument, "BAD_LINE", "0", "previous_id"},
		"date outside":     {func(r *bankv1.ImportLinesRequest) { r.Lines[0].Date = "2026-02-28" }, codes.InvalidArgument, "BAD_LINE", "0", "date"},
		"zero":             {func(r *bankv1.ImportLinesRequest) { r.Lines[0].Amount = nzd("-0") }, codes.InvalidArgument, "BAD_LINE", "0", "amount"},
		"decimal amount":   {func(r *bankv1.ImportLinesRequest) { r.Lines[0].Amount = nzd("1.5") }, codes.InvalidArgument, "BAD_LINE", "0", "amount"},
		"after the range":  {func(r *bankv1.ImportLinesRequest) { r.Lines[0].Date = "2026-03-11" }, codes.InvalidArgument, "BAD_LINE", "0", "date"},
		"leading zero":     {func(r *bankv1.ImportLinesRequest) { r.Lines[0].Amount = nzd("007") }, codes.InvalidArgument, "BAD_LINE", "0", "amount"},
		"plus sign":        {func(r *bankv1.ImportLinesRequest) { r.Lines[0].Amount = nzd("+5") }, codes.InvalidArgument, "BAD_LINE", "0", "amount"},
		"over int64":       {func(r *bankv1.ImportLinesRequest) { r.Lines[0].Amount = nzd("9223372036854775808") }, codes.InvalidArgument, "BAD_LINE", "0", "amount"},
		"control":          {func(r *bankv1.ImportLinesRequest) { r.Lines[0].Description = "a\tb" }, codes.InvalidArgument, "BAD_LINE", "0", "description"},
		"long":             {func(r *bankv1.ImportLinesRequest) { r.Lines[0].Description = strings.Repeat("é", 501) }, codes.InvalidArgument, "BAD_LINE", "0", "description"},
		"same id":          {func(r *bankv1.ImportLinesRequest) { r.Lines[1].Id = "a" }, codes.InvalidArgument, "SAME_ID_TWICE", "1", "id"},
		"currency":         {func(r *bankv1.ImportLinesRequest) { r.Lines[1].Amount.Currency = "nzd" }, codes.FailedPrecondition, "CURRENCY_MISMATCH", "1", "currency"},
		"pending date":     {func(r *bankv1.ImportLinesRequest) { r.Pending.Lines[0].Date = "" }, codes.InvalidArgument, "BAD_PENDING_LINE", "0", "date"},
		"pending amount":   {func(r *bankv1.ImportLinesRequest) { r.Pending.Lines[0].Amount = nil }, codes.InvalidArgument, "BAD_PENDING_LINE", "0", "amount"},
		"pending text":     {func(r *bankv1.ImportLinesRequest) { r.Pending.Lines[0].Description = "\x00" }, codes.InvalidArgument, "BAD_PENDING_LINE", "0", "description"},
		"pending currency": {func(r *bankv1.ImportLinesRequest) { r.Pending.Lines[0].Amount.Currency = "" }, codes.FailedPrecondition, "CURRENCY_MISMATCH", "0", "currency"},
		"balance amount":   {func(r *bankv1.ImportLinesRequest) { r.Balance.Amount = nzd("") }, codes.InvalidArgument, "BAD_BALANCE", "", "amount"},
		"balance ahead":    {func(r *bankv1.ImportLinesRequest) { r.Balance.AsOf = "2026-03-10T12:05:01Z" }, codes.InvalidArgument, "BAD_BALANCE", "", "as_of"},
		"balance currency": {func(r *bankv1.ImportLinesRequest) { r.Balance.Amount.Currency = "AUD" }, codes.FailedPrecondition, "CURRENCY_MISMATCH", "", "currency"},
		"clock ahead":      {func(r *bankv1.ImportLinesRequest) { r.PulledAt = "2026-03-10T12:05:01Z" }, codes.FailedPrecondition, "CLOCK_AHEAD", "", ""},
	}
	client, stand := serve(t, "feed")
	for name, test := range cases {
		t.Run(name, func(t *testing.T) {
			request := valid()
			test.change(request)
			var trailer metadata.MD

			_, err := client.ImportLines(t.Context(), request, grpc.Trailer(&trailer))

			first := func(key string) string { return strings.Join(trailer.Get(key), ",") }
			if status.Code(err) != test.code || first("magntre-refusal") != test.reason ||
				first("magntre-line") != test.line || first("magntre-field") != test.field {
				t.Errorf("%v, trailer %v", err, trailer)
			}
		})
	}
	if len(stand.Lines(bankAccount)) != 0 {
		t.Error("a refused request was stored")
	}
}

func TestACallerTheAccountIsNotBoundTo(t *testing.T) {
	client, _ := serve(t, "another")
	var trailer metadata.MD

	_, err := client.ImportLines(t.Context(), valid(), grpc.Trailer(&trailer))

	if status.Code(err) != codes.FailedPrecondition || strings.Join(trailer.Get("magntre-refusal"), "") != "NOT_BOUND" {
		t.Errorf("%v, trailer %v", err, trailer)
	}
}

func TestWhatIsStored(t *testing.T) {
	client, stand := serve(t, "feed")
	send := func(request *bankv1.ImportLinesRequest) *bankv1.ImportLinesResponse {
		t.Helper()
		answer, err := client.ImportLines(t.Context(), request)
		if err != nil {
			t.Fatal(err)
		}
		return answer
	}
	counts := func(got *bankv1.ImportLinesResponse, added, known, changed, gone uint32) {
		t.Helper()
		if got.GetAdded() != added || got.GetKnown() != known || got.GetChanged() != changed || got.GetGone() != gone {
			t.Errorf("answered %v", got)
		}
	}

	counts(send(valid()), 2, 0, 0, 0)
	counts(send(valid()), 0, 2, 0, 0)
	later := valid()
	later.Lines = []*bankv1.Line{line("c", "2026-03-02", "-500")}
	later.Lines[0].PreviousId, later.Pending = proto.String("a"), nil
	counts(send(later), 0, 0, 1, 1)
	if lines := stand.Lines(bankAccount); len(lines) != 2 || lines[0].Amount != "-500" || !lines[1].Gone || stand.Pending(bankAccount) != 1 {
		t.Errorf("stored %v, %d pending", lines, stand.Pending(bankAccount))
	}
	counts(send(valid()), 0, 1, 1, 0)
	nonePending := valid()
	nonePending.Pending = &bankv1.PendingLines{}
	nonePending.PulledAt = "2026-03-10T12:05:00Z"
	counts(send(nonePending), 0, 2, 0, 0)
	if stand.Pending(bankAccount) != 0 {
		t.Error("an empty list left pending lines")
	}

	older := valid()
	older.PulledAt = "2026-03-10T11:59:59Z"
	var trailer metadata.MD
	_, err := client.ImportLines(t.Context(), older, grpc.Trailer(&trailer))
	if status.Code(err) != codes.FailedPrecondition || strings.Join(trailer.Get("magntre-refusal"), "") != "STALE_PULL" {
		t.Errorf("%v, trailer %v", err, trailer)
	}
}

func TestWhichLineAPreviousIDNames(t *testing.T) {
	client, stand := serve(t, "feed")
	if _, err := client.ImportLines(t.Context(), valid()); err != nil {
		t.Fatal(err)
	}
	later := valid()
	renamed := line("c", "2026-03-02", "-500")
	renamed.PreviousId = proto.String("a")
	later.Lines = []*bankv1.Line{renamed, line("a", "2026-03-04", "-450"), line("b", "2026-03-03", "1000")}

	answer, err := client.ImportLines(t.Context(), later)

	if err != nil || answer.GetAdded() != 1 || answer.GetChanged() != 1 || answer.GetKnown() != 1 || answer.GetGone() != 0 {
		t.Errorf("answered %v, %v, stored %v", answer, err, stand.Lines(bankAccount))
	}
}
