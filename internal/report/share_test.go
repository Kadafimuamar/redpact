package report

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/wo658/redpact/internal/checkout"
	"github.com/wo658/redpact/internal/config"
	"github.com/wo658/redpact/internal/evidence"
	"github.com/wo658/redpact/internal/git"
)

func TestIssueKeys(t *testing.T) {
	tests := []struct {
		name  string
		texts []string
		want  []string
	}{
		{name: "none", texts: []string{"main", "fix typo"}, want: []string{}},
		{name: "branch", texts: []string{"feat/PAY-142-retry"}, want: []string{"PAY-142"}},
		{name: "order and once", texts: []string{"PAY-142", "fix(api): PAY-7 and PAY-142", "WAIT_LIST-3"}, want: []string{"PAY-142", "PAY-7", "WAIT_LIST-3"}},
		{name: "inside a word", texts: []string{"xSHA-256", "utf8-1"}, want: []string{}},
		{name: "number from one", texts: []string{"PAY-0 PAY-01"}, want: []string{}},
		{name: "one letter project", texts: []string{"A-1"}, want: []string{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := IssueKeys(tt.texts...); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("IssueKeys(%q) = %q, want %q", tt.texts, got, tt.want)
			}
		})
	}
}

func TestSummaryText(t *testing.T) {
	tests := []struct {
		name   string
		text   string
		format Format
		want   string
	}{
		{name: "markdown stays", text: "  ## Done\n\n- retry  added\n", format: FormatMarkdown, want: "## Done\n\n- retry  added"},
		{
			name:   "html keeps words",
			text:   `<html><head><title>x</title><style>p{}</style></head><body><h1>Retry &amp; backoff</h1><p>Adds <b>retry</b>.</p><script>fetch("https://x")</script><p>Second</p></body></html>`,
			format: FormatHTML,
			want:   "Retry & backoff\nAdds retry .\nSecond",
		},
		{name: "html blank lines", text: "<p>a</p>\n\n\n<p>b</p>", format: FormatHTML, want: "a\n\nb"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := SummaryText(tt.text, tt.format); got != tt.want {
				t.Errorf("SummaryText = %q, want %q", got, tt.want)
			}
		})
	}
	long := SummaryText(strings.Repeat("가", cardSummaryRunes+10), FormatMarkdown)
	if n := len([]rune(long)); n != cardSummaryRunes || !strings.HasSuffix(long, "…") {
		t.Errorf("a long summary has %d runes, ending %q; want %d ending with …", n, long[len(long)-6:], cardSummaryRunes)
	}
}

func TestSign(t *testing.T) {
	// echo -n '{"a":1}' | openssl dgst -sha256 -hmac key
	want := "sha256=88a67f24bbcdaed0e6c997404bb79a743baf44c6bab2f4c27328e3009d22e342"
	got := Sign([]byte(`{"a":1}`), []byte("key"))
	if got != want {
		t.Fatalf("Sign = %q, want %q", got, want)
	}
	if got == Sign([]byte(`{"a":2}`), []byte("key")) || got == Sign([]byte(`{"a":1}`), []byte("other")) {
		t.Error("Sign gives the same value for another body or key")
	}
}

func shareView(verdict *evidence.Verdict, summary *SummaryView) View {
	state := evidence.StateBlocked
	return View{
		ID: "c1", CheckoutID: "c1", Version: 2, State: evidence.ReportStateReview, Summary: summary,
		Facts: Facts{
			Branch: "feat/PAY-142-retry", Base: "main", Head: "abc123", Ahead: 2,
			Files:       git.DiffStat{Changed: 3, Insertions: 40, Deletions: 2},
			Verdict:     verdict,
			NewFailures: []string{"unit"},
			Commits:     []Commit{{SHA: "abc123", Message: "fix: retry PAY-7 too", Author: "dev", At: time.Date(2026, 12, 16, 8, 30, 0, 0, time.UTC), Verdict: &state}},
		},
		Delivery: evidence.NoDelivery(),
	}
}

func TestNewCard(t *testing.T) {
	at := time.Date(2026, 12, 16, 9, 0, 0, 0, time.FixedZone("KST", 9*3600))
	v := shareView(&evidence.Verdict{State: evidence.StateBlocked, Reasons: []evidence.Reason{evidence.ReasonNewFailures}}, &SummaryView{Text: "<p>Adds retry</p>", Format: FormatHTML, Stale: true})
	card := NewCard(evidence.Checkout{ID: "c1", Repo: "/home/me/src/payments", Branch: "old"}, v, at)
	if card.Schema != CardSchema || card.Repo != "payments" || card.Branch != "feat/PAY-142-retry" || card.Version != 2 {
		t.Errorf("card names = %+v", card)
	}
	if !card.SentAt.Equal(at) || card.SentAt.Location() != time.UTC {
		t.Errorf("SentAt = %v, want %v in UTC", card.SentAt, at)
	}
	if want := []string{"PAY-142", "PAY-7"}; !reflect.DeepEqual(card.Issues, want) {
		t.Errorf("Issues = %q, want %q", card.Issues, want)
	}
	if card.Summary != "Adds retry" || !card.Stale {
		t.Errorf("Summary = %q stale %v, want the HTML's words, stale", card.Summary, card.Stale)
	}
	if card.Files != (CardFiles{Changed: 3, Insertions: 40, Deletions: 2}) || len(card.Commits) != 1 || card.Delivery.State != evidence.DeliveryStateNone {
		t.Errorf("card facts = %+v", card)
	}
	b, err := json.Marshal(NewCard(evidence.Checkout{ID: "c2"}, View{}, at))
	if err != nil {
		t.Fatal(err)
	}
	for _, list := range []string{`"issues":[]`, `"newFailures":[]`, `"conflicts":[]`, `"commits":[]`, `"verdict":null`} {
		if !bytes.Contains(b, []byte(list)) {
			t.Errorf("an empty card has no %s: %s", list, b)
		}
	}
}

type shareReports struct{ v View }

func (r shareReports) Get(context.Context, string) (View, error) { return r.v, nil }

type shareCheckouts map[string]evidence.Checkout

func (c shareCheckouts) Get(id string) (evidence.Checkout, bool) {
	co, ok := c[id]
	return co, ok
}

type fixedClock struct{ t time.Time }

func (c fixedClock) Now() time.Time { return c.t }

type received struct {
	mu        sync.Mutex
	bodies    [][]byte
	signature []string
	status    int
}

func (r *received) ServeHTTP(w http.ResponseWriter, req *http.Request) {
	b, _ := io.ReadAll(req.Body)
	r.mu.Lock()
	defer r.mu.Unlock()
	r.bodies = append(r.bodies, b)
	r.signature = append(r.signature, req.Header.Get(SignatureHeader))
	if r.status != 0 {
		w.WriteHeader(r.status)
	}
}

func TestSharerHeard(t *testing.T) {
	verdict := &evidence.Verdict{State: evidence.StateReady, Reasons: []evidence.Reason{}}
	checkouts := shareCheckouts{"c1": {ID: "c1", Repo: "/src/payments"}}
	event := evidence.Event{Type: evidence.RunFinished, CheckoutID: "c1"}
	tests := []struct {
		name   string
		local  func(url string) (config.Local, error)
		view   View
		events []evidence.Event
		status int
		sent   []bool
		signed bool
	}{
		{
			name: "signed card once per change",
			local: func(u string) (config.Local, error) {
				return config.Local{Secrets: map[string]string{"K": "key"}, Share: &config.Share{URL: u, Key: "K"}}, nil
			},
			view:   shareView(verdict, nil),
			events: []evidence.Event{event, {Type: evidence.ReportUpdated, CheckoutID: "c1"}},
			sent:   []bool{true, false},
			signed: true,
		},
		{
			name:   "unsigned",
			local:  func(u string) (config.Local, error) { return config.Local{Share: &config.Share{URL: u}}, nil },
			view:   shareView(verdict, nil),
			events: []evidence.Event{event},
			sent:   []bool{true},
		},
		{
			name:   "sharing off",
			local:  func(string) (config.Local, error) { return config.Local{}, nil },
			view:   shareView(verdict, nil),
			events: []evidence.Event{event},
			sent:   []bool{false},
		},
		{
			name:   "config.json unreadable",
			local:  func(string) (config.Local, error) { return config.Local{}, errors.New("bad") },
			view:   shareView(verdict, nil),
			events: []evidence.Event{event},
			sent:   []bool{false},
		},
		{
			name:  "events that change nothing on a card",
			local: func(u string) (config.Local, error) { return config.Local{Share: &config.Share{URL: u}}, nil },
			view:  shareView(verdict, nil),
			events: []evidence.Event{
				{Type: evidence.TestLog, CheckoutID: "c1"},
				{Type: evidence.RunFinished},
				{Type: evidence.RunFinished, CheckoutID: "unknown"},
			},
			sent: []bool{false, false, false},
		},
		{
			name:   "nothing to show yet",
			local:  func(u string) (config.Local, error) { return config.Local{Share: &config.Share{URL: u}}, nil },
			view:   shareView(nil, nil),
			events: []evidence.Event{event},
			sent:   []bool{false},
		},
		{
			name:   "refused card is sent again",
			local:  func(u string) (config.Local, error) { return config.Local{Share: &config.Share{URL: u}}, nil },
			view:   shareView(verdict, nil),
			events: []evidence.Event{event, event},
			status: http.StatusForbidden,
			sent:   []bool{false, false},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := &received{status: tt.status}
			srv := httptest.NewServer(rec)
			defer srv.Close()
			var log bytes.Buffer
			s := NewSharer(ShareDeps{
				Local:     func() (config.Local, error) { return tt.local(srv.URL + "/public/secret-token") },
				Reports:   shareReports{tt.view},
				Checkouts: checkouts,
				Clock:     fixedClock{time.Date(2026, 12, 16, 0, 0, 0, 0, time.UTC)},
				Log:       &log,
			})
			for i, e := range tt.events {
				if got := s.Heard(context.Background(), e); got != tt.sent[i] {
					t.Errorf("event %d (%s) sent = %v, want %v", i, e.Type, got, tt.sent[i])
				}
			}
			if strings.Contains(log.String(), "secret-token") {
				t.Errorf("the log names the address: %q", log.String())
			}
			if tt.status != 0 {
				if len(rec.bodies) != len(tt.events) {
					t.Errorf("the receiver heard %d cards, want %d: a refused card is not remembered", len(rec.bodies), len(tt.events))
				}
				return
			}
			want := 0
			for _, ok := range tt.sent {
				if ok {
					want++
				}
			}
			if len(rec.bodies) != want {
				t.Fatalf("the receiver heard %d cards, want %d", len(rec.bodies), want)
			}
			if want == 0 {
				return
			}
			var card Card
			if err := json.Unmarshal(rec.bodies[0], &card); err != nil || card.Schema != CardSchema || card.Checkout != "c1" {
				t.Errorf("card = %+v, %v", card, err)
			}
			if wantSig := Sign(rec.bodies[0], []byte("key")); tt.signed != (rec.signature[0] == wantSig) || (!tt.signed && rec.signature[0] != "") {
				t.Errorf("signature = %q, signed %v", rec.signature[0], tt.signed)
			}
		})
	}
}

func TestSharerFollow(t *testing.T) {
	rec := &received{}
	srv := httptest.NewServer(rec)
	defer srv.Close()
	s := NewSharer(ShareDeps{
		Local:     func() (config.Local, error) { return config.Local{Share: &config.Share{URL: srv.URL}}, nil },
		Reports:   shareReports{shareView(&evidence.Verdict{State: evidence.StateReady}, nil)},
		Checkouts: shareCheckouts{"c1": {ID: "c1"}},
		Clock:     fixedClock{time.Now()},
	})
	bus := checkout.NewBus(10)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		s.Follow(ctx, bus)
		close(done)
	}()
	deadline := time.Now().Add(5 * time.Second)
	for {
		bus.Publish(evidence.Event{Type: evidence.RunFinished, CheckoutID: "c1"})
		rec.mu.Lock()
		n := len(rec.bodies)
		rec.mu.Unlock()
		if n == 1 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("no card was sent for a finished run")
		}
		time.Sleep(10 * time.Millisecond)
	}
	cancel()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Follow did not stop with its context")
	}
}

// The Forge app in forge/ reads this card in its own tests, so the two
// sides agree on its shape. Run with REDPACT_UPDATE_CARD=1 to write it
// again after a change to Card, and bump CardSchema if a field changed
// meaning.
func TestCardContract(t *testing.T) {
	const golden = "../../forge/test/card.json"
	v := shareView(&evidence.Verdict{State: evidence.StateBlocked, Reasons: []evidence.Reason{evidence.ReasonNewFailures}}, &SummaryView{Text: "## Retry\n\nAdds retry with backoff to the payment client.", Format: FormatMarkdown})
	card := NewCard(evidence.Checkout{ID: "c1", Repo: "/src/payments"}, v, time.Date(2026, 12, 16, 9, 0, 0, 0, time.UTC))
	got, err := json.MarshalIndent(card, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	got = append(got, '\n')
	if os.Getenv("REDPACT_UPDATE_CARD") != "" {
		if err := os.WriteFile(golden, got, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(golden)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		t.Errorf("the card differs from %s; the Forge app reads that shape:\n%s", golden, got)
	}
}
