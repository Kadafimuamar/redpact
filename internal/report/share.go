package report

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"html"
	"io"
	"net/http"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/wo658/redpact/internal/checkout"
	"github.com/wo658/redpact/internal/config"
	"github.com/wo658/redpact/internal/evidence"
)

// CardSchema names the shape of a Card; a receiver checks it before it
// reads the rest. Change it when a field changes meaning or goes away.
const CardSchema = "redpact.card/1"

// SignatureHeader carries "sha256=" and the hex HMAC-SHA256 of a card's
// body under the secret config.json's share.key names.
const SignatureHeader = "X-Redpact-Signature"

// Limits that keep a card small enough for any receiver's store: a Forge
// app keeps it as one value.
const (
	cardSummaryRunes = 4000
	cardCommits      = 20
	cardNames        = 50
)

// Card is what leaves the machine when config.json shares verdicts: what a
// person reviewing the work elsewhere needs, never logs, code or secrets.
type Card struct {
	Schema string    `json:"schema"`
	SentAt time.Time `json:"sentAt"`
	// Checkout names the worktree on this machine; with Repo it keys the
	// card at the receiver.
	Checkout string `json:"checkout"`
	// Repo is the repository folder's name, not its path.
	Repo   string `json:"repo"`
	Branch string `json:"branch"`
	Base   string `json:"base"`
	Head   string `json:"head"`
	// Issues are issue keys such as PAY-142 found in the branch and the
	// commit subjects, in the order they appear.
	Issues []string `json:"issues"`
	// Verdict is nil until a full run judged the code.
	Verdict     *evidence.Verdict    `json:"verdict"`
	State       evidence.ReportState `json:"state"`
	Version     int                  `json:"version"`
	Summary     string               `json:"summary"`
	Stale       bool                 `json:"stale"`
	NewFailures []string             `json:"newFailures"`
	Conflicts   []string             `json:"conflicts"`
	Ahead       int                  `json:"ahead"`
	Behind      int                  `json:"behind"`
	Files       CardFiles            `json:"files"`
	Commits     []CardCommit         `json:"commits"`
	Delivery    CardDelivery         `json:"delivery"`
}

// CardFiles counts the work's changes against its base.
type CardFiles struct {
	Changed    int `json:"changed"`
	Insertions int `json:"insertions"`
	Deletions  int `json:"deletions"`
}

// CardCommit is one commit of the work, newest first as the report lists
// them.
type CardCommit struct {
	SHA     string          `json:"sha"`
	Message string          `json:"message"`
	Author  string          `json:"author"`
	At      time.Time       `json:"at"`
	Verdict *evidence.State `json:"verdict"`
}

// CardDelivery is where the merge stands; URL is an open pull request.
type CardDelivery struct {
	State evidence.DeliveryState `json:"state"`
	Into  string                 `json:"into"`
	URL   string                 `json:"url"`
}

// NewCard builds the card of a checkout's report view.
func NewCard(c evidence.Checkout, v View, at time.Time) Card {
	f := v.Facts
	card := Card{
		Schema:      CardSchema,
		SentAt:      at.UTC(),
		Checkout:    c.ID,
		Repo:        filepath.Base(c.Repo),
		Branch:      f.Branch,
		Base:        f.Base,
		Head:        f.Head,
		Verdict:     f.Verdict,
		State:       v.State,
		Version:     v.Version,
		NewFailures: first(f.NewFailures, cardNames),
		Conflicts:   first(f.Conflicts, cardNames),
		Ahead:       f.Ahead,
		Behind:      f.Behind,
		Files:       CardFiles{Changed: f.Files.Changed, Insertions: f.Files.Insertions, Deletions: f.Files.Deletions},
		Commits:     []CardCommit{},
		Delivery:    CardDelivery{State: v.Delivery.State, Into: v.Delivery.Into, URL: v.Delivery.URL},
	}
	if card.Branch == "" {
		card.Branch = c.Branch
	}
	texts := []string{card.Branch}
	for _, cm := range f.Commits {
		texts = append(texts, cm.Message)
		if len(card.Commits) < cardCommits {
			card.Commits = append(card.Commits, CardCommit(cm))
		}
	}
	card.Issues = IssueKeys(texts...)
	if s := v.Summary; s != nil {
		card.Summary, card.Stale = SummaryText(s.Text, s.Format), s.Stale
	}
	return card
}

func first(names []string, n int) []string {
	if names == nil {
		return []string{}
	}
	return slices.Clone(names[:min(len(names), n)])
}

// issueKey is a Jira issue key: a project key of an uppercase letter and
// letters, digits or underscores, a dash and a number. It must stand
// alone, so feat/PAY-142-retry finds PAY-142 and SHA-256 inside a word
// such as xSHA-256 finds nothing.
var issueKey = regexp.MustCompile(`(^|[^A-Za-z0-9])([A-Z][A-Z0-9_]+-[1-9][0-9]*)`)

// IssueKeys returns the issue keys in texts, each once, in the order they
// first appear.
func IssueKeys(texts ...string) []string {
	keys := []string{}
	for _, t := range texts {
		for _, m := range issueKey.FindAllStringSubmatch(t, -1) {
			if !slices.Contains(keys, m[2]) {
				keys = append(keys, m[2])
			}
		}
	}
	return keys
}

var (
	unseen = regexp.MustCompile(`(?is)<(script|style|head|template)\b.*?</(script|style|head|template)>`)
	breaks = regexp.MustCompile(`(?i)<(br|/p|/div|/li|/h[1-6]|/tr|/section|/article)\b[^>]*>`)
	tags   = regexp.MustCompile(`<[^>]*>`)
	blanks = regexp.MustCompile(`[ \t\r\f\v]+`)
	gaps   = regexp.MustCompile(`\n\s*\n+`)
)

// SummaryText returns a summary as plain text short enough for a card. An
// HTML report is a page for the web UI's sandbox; a card keeps only its
// words, so nothing it runs or loads leaves the machine.
func SummaryText(text string, format Format) string {
	if format == FormatHTML {
		text = unseen.ReplaceAllString(text, "")
		text = breaks.ReplaceAllString(text, "\n")
		text = html.UnescapeString(tags.ReplaceAllString(text, " "))
		text = blanks.ReplaceAllString(text, " ")
		lines := strings.Split(text, "\n")
		for i, l := range lines {
			lines[i] = strings.TrimSpace(l)
		}
		text = gaps.ReplaceAllString(strings.Join(lines, "\n"), "\n\n")
	}
	text = strings.TrimSpace(text)
	if r := []rune(text); len(r) > cardSummaryRunes {
		text = strings.TrimSpace(string(r[:cardSummaryRunes-1])) + "…"
	}
	return text
}

// Sign returns the SignatureHeader value of body under key.
func Sign(body, key []byte) string {
	mac := hmac.New(sha256.New, key)
	mac.Write(body)
	return "sha256=" + hex.EncodeToString(mac.Sum(nil))
}

// ShareDeps is what a Sharer reads.
type ShareDeps struct {
	// Local reads config.json; it is read for every card, so turning
	// sharing on or off takes effect without a restart.
	Local   func() (config.Local, error)
	Reports interface {
		Get(ctx context.Context, id string) (View, error)
	}
	Checkouts interface {
		Get(id string) (evidence.Checkout, bool)
	}
	Client *http.Client
	Clock  evidence.Clock
	// Log hears cards that could not be sent; the address and key never
	// appear in it.
	Log io.Writer
}

// Sharer sends a checkout's card when its verdict, report or delivery
// changes, and only when the card says something new.
type Sharer struct {
	deps ShareDeps
	mu   sync.Mutex
	// sent is the last card body sent per checkout, without its time.
	sent map[string]string
}

// NewSharer returns a Sharer.
func NewSharer(deps ShareDeps) *Sharer {
	if deps.Client == nil {
		deps.Client = &http.Client{Timeout: 15 * time.Second}
	}
	return &Sharer{deps: deps, sent: map[string]string{}}
}

// ShareBus is the runtime's event bus.
type ShareBus interface {
	Subscribe(after int, replay bool, run string) ([]checkout.Entry, <-chan checkout.Entry, func())
}

// Follow sends cards as the bus hears changes, until ctx ends. Cards go
// out one at a time beside the bus, so a slow receiver never holds an
// event back; when the bus drops this subscriber for falling behind, it
// subscribes again.
func (s *Sharer) Follow(ctx context.Context, bus ShareBus) {
	queue := make(chan evidence.Event, 256)
	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			case e := <-queue:
				s.Heard(ctx, e)
			}
		}
	}()
	for ctx.Err() == nil {
		_, entries, cancel := bus.Subscribe(0, false, "")
		for open := true; open; {
			select {
			case <-ctx.Done():
				open = false
			case en, ok := <-entries:
				if !ok {
					open = false
					continue
				}
				if shareable(en.Event) {
					select {
					case queue <- en.Event:
					default: // a full queue already holds a change to share
					}
				}
			}
		}
		cancel()
	}
}

func shareable(e evidence.Event) bool {
	switch e.Type {
	case evidence.RunFinished, evidence.ReportUpdated, evidence.MergeState:
		return e.CheckoutID != ""
	}
	return false
}

// Heard sends the card of the checkout an event names when the event can
// change it. It returns whether a card was sent.
func (s *Sharer) Heard(ctx context.Context, e evidence.Event) bool {
	if !shareable(e) {
		return false
	}
	local, err := s.deps.Local()
	if err != nil || local.Share == nil {
		return false
	}
	c, ok := s.deps.Checkouts.Get(e.CheckoutID)
	if !ok {
		return false
	}
	v, err := s.deps.Reports.Get(ctx, e.CheckoutID)
	if err != nil {
		return false
	}
	card := NewCard(c, v, s.deps.Clock.Now())
	// Work with no verdict and no summary has nothing to show yet.
	if card.Verdict == nil && card.Summary == "" {
		return false
	}
	if !s.changed(card) {
		return false
	}
	if err := s.send(ctx, *local.Share, local.Secrets, card); err != nil {
		s.forget(card.Checkout)
		if s.deps.Log != nil {
			fmt.Fprintf(s.deps.Log, "redpact: the card of %s was not shared: %v\n", card.Branch, err)
		}
		return false
	}
	return true
}

func (s *Sharer) changed(card Card) bool {
	card.SentAt = time.Time{}
	b, _ := json.Marshal(card)
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.sent[card.Checkout] == string(b) {
		return false
	}
	s.sent[card.Checkout] = string(b)
	return true
}

func (s *Sharer) forget(checkout string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.sent, checkout)
}

func (s *Sharer) send(ctx context.Context, share config.Share, secrets map[string]string, card Card) error {
	body, err := json.Marshal(card)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, share.URL, bytes.NewReader(body))
	if err != nil {
		// The error would repeat the address, which is a credential.
		return fmt.Errorf("share.url cannot be requested")
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "redpact")
	if share.Key != "" {
		req.Header.Set(SignatureHeader, Sign(body, []byte(secrets[share.Key])))
	}
	resp, err := s.deps.Client.Do(req)
	if err != nil {
		return fmt.Errorf("the receiver could not be reached")
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<16)) // drain so the connection is reused
	if resp.StatusCode >= 300 {
		return fmt.Errorf("the receiver answered %s", resp.Status)
	}
	return nil
}
