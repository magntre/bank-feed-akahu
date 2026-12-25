package main

import (
	"context"
	"errors"
	"net"
	"slices"
	"strings"
	"testing"
	"time"

	bankv1 "github.com/magntre/bank-feed-akahu/gen/magntre/bank/v1"
	"github.com/magntre/bank-feed-akahu/internal/akahu"
	"github.com/magntre/bank-feed-akahu/internal/config"
	"github.com/magntre/bank-feed-akahu/internal/fakeaccounting"
	"github.com/magntre/bank-feed-akahu/internal/feed"
	"github.com/magntre/bank-feed-akahu/internal/send"
	"github.com/magntre/bank-feed-akahu/internal/testpki"
	platformv1 "github.com/magntre/core/gen/magntre/platform/v1"
	"github.com/magntre/core/tlsprofile"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"google.golang.org/grpc/test/bufconn"
)

const (
	bankAccount       = "00000000-0000-4000-8000-000000000001"
	secondBankAccount = "00000000-0000-4000-8000-000000000002"
	sendingFile       = `{"time_zone": "Pacific/Auckland",
  "core": {"address": "localhost:443", "ca_file": "ca.pem", "secret_file": "core.secret"},
  "connections": [{"name": "home", "tenant": "tenant-one", "app_token_file": "a", "user_token_file": "u",
   "accounts": [{"akahu_id": "acc_one", "bank_account_id": "` + bankAccount + `"}]}]}`
)

type delivery struct {
	days   int
	failed error
}

type deliveries struct {
	zone     *time.Location
	answers  []error
	made     []delivery
	lines    []int
	source   *bank
	connects []error
}

func (d *deliveries) Send(ctx context.Context, to send.Destination, statement feed.Statement, _ time.Time) (send.Result, error) {
	from, _ := time.ParseInLocation(time.DateOnly, statement.From, d.zone)
	until, _ := time.ParseInLocation(time.DateOnly, statement.To, d.zone)
	var failed error
	if len(d.answers) > 0 {
		failed, d.answers = d.answers[0], d.answers[1:]
	}
	if to.Tenant != "tenant-one" || (to.BankAccount != bankAccount && to.BankAccount != secondBankAccount) {
		failed = errors.New("sent to another destination")
	}
	if deadline, bounded := ctx.Deadline(); !bounded || time.Until(deadline) > accountTimeout {
		failed = errors.New("the account has no time bound of its own")
	}
	d.lines = append(d.lines, len(statement.Lines))
	d.made = append(d.made, delivery{days: int(until.Sub(from).Round(24*time.Hour)/(24*time.Hour)) + 1, failed: failed})
	return send.Result{Added: 2, LeftOut: 1}, failed
}

func (d *deliveries) connect(context.Context, config.Core) (sending, func(), error) {
	if len(d.connects) > 0 {
		err := d.connects[0]
		d.connects = d.connects[1:]
		if err != nil {
			return nil, nil, err
		}
	}
	return d, func() {}, nil
}

func running(t *testing.T, sender *deliveries, runs int, step time.Duration) (int, string, string, []time.Duration) {
	t.Helper()
	return runningFile(t, sendingFile, sender, runs, step)
}

func runningFile(t *testing.T, file string, sender *deliveries, runs int, step time.Duration) (int, string, string, []time.Duration) {
	t.Helper()
	sender.zone, _ = time.LoadLocation("Pacific/Auckland")
	now := time.Date(2026, 3, 10, 0, 0, 0, 0, time.UTC)
	var waits []time.Duration
	var out, problems strings.Builder
	if sender.source == nil {
		sender.source = &bank{}
	}
	sender.source.listed = []akahu.Account{held("acc_one", "NZD"), held("acc_two", "NZD")}
	code := run(t.Context(), []string{"run", "config.json"}, commands{
		connect: connected(sender.source), platform: sender.connect, out: &out, errors: &problems,
		read: trusting(t, map[string]string{"config.json": file, "a": "marker-app", "u": "marker-user"}),
		now:  func() time.Time { return now },
		wait: func(_ context.Context, delay time.Duration) error {
			waits = append(waits, delay)
			now = now.Add(step)
			if len(waits) == runs {
				return context.Canceled
			}
			return nil
		},
	})
	if said := out.String() + problems.String(); strings.Contains(said, "marker-") {
		t.Errorf("a token is shown: %s", said)
	}
	return code, out.String(), problems.String(), waits
}

func daysOf(made []delivery) (days []int) {
	for _, one := range made {
		days = append(days, one.days)
	}
	return days
}

func TestRunReadsLongAtTheStartAndEveryThirtyDays(t *testing.T) {
	sender := &deliveries{}

	code, out, problems, waits := running(t, sender, 4, 15*24*time.Hour)

	if code != 0 || problems != "" || !slices.Equal(daysOf(sender.made), []int{90, 30, 90, 30}) || waits[0] != 24*time.Hour {
		t.Errorf("exit %d, days %v, waits %v, %s", code, daysOf(sender.made), waits, problems)
	}
	if !strings.Contains(out, "2 added, 0 known") || !strings.Contains(out, "1 pending lines") || !strings.Contains(out, "run ended") {
		t.Error(out)
	}
}

func TestTheLongWindowIsReadAgainUntilARunSucceeds(t *testing.T) {
	sender := &deliveries{connects: []error{errors.New("the core is away")}, answers: []error{errors.New("refused")}}

	_, _, problems, _ := running(t, sender, 4, time.Hour)

	if !slices.Equal(daysOf(sender.made), []int{90, 90, 30}) ||
		!strings.Contains(problems, "nothing is sent: the core is away") || !strings.Contains(problems, "account acc_one: refused") {
		t.Errorf("days %v, %s", daysOf(sender.made), problems)
	}
}

func TestRunNeedsItsSettings(t *testing.T) {
	cases := map[string]struct{ old, new, want string }{
		"no core":            {`"core": {"address": "localhost:443", "ca_file": "ca.pem", "secret_file": "core.secret"},`, ``, "run needs core"},
		"no secret":          {`, "secret_file": "core.secret"`, ``, "run needs core"},
		"no account":         {`[{"akahu_id": "acc_one", "bank_account_id": "` + bankAccount + `"}]`, `[]`, "needs an account"},
		"upper case":         {bankAccount, "0000000A-0000-4000-8000-000000000001", "not a UUID"},
		"no address":         {`"address": "localhost:443", `, ``, "run needs core"},
		"no ca file":         {`"ca_file": "ca.pem", `, ``, "run needs core"},
		"a gap between runs": {`"time_zone"`, `"window_days": 2, "interval_hours": 48, "time_zone"`, "must cover more than interval_hours"},
		"not a uuid":         {bankAccount, "example", "not a UUID"},
		"no interval":        {`"time_zone"`, `"interval_hours": 0, "time_zone"`, "interval_hours"},
		"short window":       {`"time_zone"`, `"long_window_days": 7, "time_zone"`, "long_window_days is not window_days (30)"},
	}
	for name, test := range cases {
		t.Run(name, func(t *testing.T) {
			changed := strings.Replace(sendingFile, test.old, test.new, 1)

			code, _, problems := runWith(t, map[string]string{"config.json": changed}, nil, "run", "config.json")

			if code != exitUsage || !strings.Contains(problems, test.want) {
				t.Errorf("exit %d, %s", code, problems)
			}
		})
	}
}

type coreStandIn struct {
	platformv1.UnimplementedRegistryServiceServer
	platformv1.UnimplementedTokenServiceServer
	authorizations []string
}

func (c *coreStandIn) List(ctx context.Context, _ *platformv1.ListRequest) (*platformv1.ListResponse, error) {
	sent, _ := metadata.FromIncomingContext(ctx)
	c.authorizations = sent.Get("authorization")
	return &platformv1.ListResponse{Targets: []*platformv1.Target{{Name: "accounting", Address: "localhost:443"}}}, nil
}

func (c *coreStandIn) Mint(_ context.Context, request *platformv1.MintRequest) (*platformv1.MintResponse, error) {
	if request.GetTarget() != "accounting" || request.GetTenant() != "tenant-one" ||
		!slices.Equal(request.GetMethods(), []string{bankv1.BankService_ImportLines_FullMethodName}) {
		return nil, status.Error(codes.PermissionDenied, "not what the run needs")
	}
	return &platformv1.MintResponse{Token: "invented", ExpiresIn: 60}, nil
}

func TestTheConnectorReachesAccountingThroughTheCore(t *testing.T) {
	authority := testpki.New(t)
	settings, err := tlsprofile.Server(authority.Server, authority.Pool)
	if err != nil {
		t.Fatal(err)
	}
	core := &coreStandIn{}
	caller := func(ctx context.Context) (string, string, error) {
		sent, _ := metadata.FromIncomingContext(ctx)
		if !slices.Equal(sent.Get("authorization"), []string{"Bearer invented"}) {
			return "", "", status.Error(codes.Unauthenticated, "not the minted token")
		}
		return "feed", "tenant-one", nil
	}
	accounting := fakeaccounting.New(time.Now, caller,
		fakeaccounting.Account{Tenant: "tenant-one", ID: bankAccount, Currency: "NZD", BoundTo: "feed"})
	server := grpc.NewServer(grpc.Creds(credentials.NewTLS(settings)))
	platformv1.RegisterRegistryServiceServer(server, core)
	platformv1.RegisterTokenServiceServer(server, core)
	bankv1.RegisterBankServiceServer(server, accounting)
	listener := bufconn.Listen(1 << 20)
	go func() { _ = server.Serve(listener) }()
	t.Cleanup(server.Stop)
	secret := strings.Repeat("s", 43)
	connect := connectPlatform(files(map[string]string{"ca.pem": string(authority.PEM), "core.secret": secret + "\n"}),
		grpc.WithContextDialer(func(ctx context.Context, _ string) (net.Conn, error) { return listener.DialContext(ctx) }),
		grpc.WithNoProxy())

	sender, disconnect, err := connect(t.Context(), config.Core{Address: "localhost:443", CAFile: "ca.pem", SecretFile: "core.secret"})
	if err != nil {
		t.Fatal(err)
	}
	defer disconnect()
	result, err := sender.Send(t.Context(), send.Destination{Tenant: "tenant-one", BankAccount: bankAccount},
		feed.Statement{From: "2026-03-01", To: "2026-03-02", Lines: []feed.Line{{ID: "a", Date: "2026-03-01", Amount: 1}}},
		time.Now())

	if err != nil || result.Added != 1 || !slices.Equal(core.authorizations, []string{"Secret " + secret}) {
		t.Errorf("%+v, %v, the core was sent %d entries", result, err, len(core.authorizations))
	}
}

func TestTheConnectorSaysWhichFileItCannotUse(t *testing.T) {
	authority := string(testpki.New(t).PEM)
	cases := map[string]struct {
		contents map[string]string
		want     string
	}{
		"no authority": {nil, "certificate authority of the platform cannot be read"},
		"not one":      {map[string]string{"ca": "x"}, "holds no certificate"},
		"no secret":    {map[string]string{"ca": authority}, "core secret cannot be read: file does not exist"},
		"not a secret": {map[string]string{"ca": authority, "secret": "short"}, "43 printable"},
	}
	for name, test := range cases {
		_, _, err := connectPlatform(files(test.contents))(t.Context(), config.Core{Address: "localhost:443", CAFile: "ca", SecretFile: "secret"})

		if err == nil || !strings.Contains(err.Error(), test.want) || strings.Contains(err.Error(), "short") {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestAnAccountNotSentForLongerThanTheWindowIsReadLong(t *testing.T) {
	sender := &deliveries{answers: []error{nil, errors.New("refused")}}
	file := strings.Replace(sendingFile, `"time_zone"`, `"window_days": 14, "time_zone"`, 1)

	runningFile(t, file, sender, 4, 10*24*time.Hour)

	if !slices.Equal(daysOf(sender.made), []int{90, 14, 90, 14}) {
		t.Errorf("days %v", daysOf(sender.made))
	}
}

func TestAnAccountThatFailsDoesNotHoldTheOthersToTheLongWindow(t *testing.T) {
	two := strings.Replace(sendingFile, `"accounts": [`,
		`"accounts": [{"akahu_id": "acc_two", "bank_account_id": "`+secondBankAccount+`"},`, 1)
	cases := map[string]*deliveries{
		"refused by accounting": {answers: []error{errors.New("refused")}},
		"not read":              {source: &bank{failures: map[string]error{"acc_two": akahu.ErrBadAnswer}}},
	}
	want := map[string][]int{"refused by accounting": {90, 90, 30, 90}, "not read": {90, 30}}
	for name, sender := range cases {
		t.Run(name, func(t *testing.T) {
			runningFile(t, two, sender, 2, time.Hour)

			if !slices.Equal(daysOf(sender.made), want[name]) || sender.lines[0] != 6 {
				t.Errorf("days %v, lines %v", daysOf(sender.made), sender.lines)
			}
		})
	}
}

func TestAStoppedRunSaysSo(t *testing.T) {
	ctx, stop := context.WithCancel(t.Context())
	var out, problems strings.Builder

	run(ctx, []string{"run", "config.json"}, commands{
		connect: connected(&bank{}), out: &out, errors: &problems, now: time.Now,
		read: trusting(t, map[string]string{"config.json": sendingFile, "a": "app", "u": "user"}),
		platform: func(context.Context, config.Core) (sending, func(), error) {
			stop()
			return nil, nil, context.Canceled
		},
		wait: func(ctx context.Context, _ time.Duration) error { return ctx.Err() },
	})

	if !strings.Contains(out.String(), "because it was stopped") {
		t.Error(out.String())
	}
}

func TestEveryAccountGetsATurnToGoFirst(t *testing.T) {
	two := []config.Account{{AkahuID: "a"}, {AkahuID: "b"}}
	settings := config.Config{Connections: []config.Connection{
		{Name: "one", Accounts: two}, {Name: "two", Accounts: two},
	}}
	first := map[string]bool{}

	for turn := range 12 {
		connection := inTurn(settings, turn).Connections[0]
		if len(connection.Accounts) > 0 {
			first[connection.Name+" "+connection.Accounts[0].AkahuID] = true
		}
	}

	inTurn(config.Config{Connections: []config.Connection{{Name: "empty"}}}, 1)

	if len(first) != 4 || two[0].AkahuID != "a" || settings.Connections[0].Name != "one" {
		t.Errorf("first at some turn: %v", first)
	}
}
