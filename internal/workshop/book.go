package workshop

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"
)

// Dates are "2027-01-31" and times "09:30", local to the studio, so they sort
// and compare as plain text and mean the same whatever the computer's timezone.
const (
	dateForm   = "2006-01-02"
	momentForm = "2006-01-02 15:04"
)

// Book is everything the tool stores. Nothing in it is ever deleted: a class or
// a booking is cancelled, a payment is reversed, and both stay on the record.
type Book struct {
	Version   int        `json:"version"`
	Settings  Settings   `json:"settings"`
	Workshops []Workshop `json:"workshops"`
	Runs      []Run      `json:"classes"`
	Bookings  []Booking  `json:"bookings"`
	Payments  []Payment  `json:"payments"`
	Page      PageRecord `json:"page"`
}

// Settings are the studio's own details.
type Settings struct {
	Studio   string `json:"studio"`
	Market   Market `json:"market"`
	WhatsApp string `json:"whatsapp"` // international digits, no plus
	UPI      string `json:"upi"`
	GCash    string `json:"gcash"`
	Policy   string `json:"policy"`
	HoldDays int    `json:"holdDays"`
}

// Workshop is something the studio teaches. A class is one dated run of it.
type Workshop struct {
	ID       string      `json:"id"`
	Title    string      `json:"title"`
	Craft    string      `json:"craft"`
	Level    string      `json:"level"`
	About    string      `json:"about"`
	Includes string      `json:"includes"`
	Cap      int         `json:"cap"`
	Planned  int         `json:"planned"`
	Kit      []KitItem   `json:"kit"`
	Fixed    []FixedCost `json:"fixed"`
	Profit   int64       `json:"profitMinor"`
	TaxBps   int64       `json:"taxBps"`
	RoundTo  int64       `json:"roundToMinor"`
	OwnPrice int64       `json:"ownPriceMinor"`
	Deposit  int64       `json:"depositMinor"`
	Archived bool        `json:"archived"`
}

// Session is one sitting. A multi-session class has several, and one booking
// covers them all.
type Session struct {
	Date  string `json:"date"`
	Start string `json:"start"`
	End   string `json:"end"`
}

func (s Session) begins() string { return s.Date + " " + s.Start }
func (s Session) ends() string   { return s.Date + " " + s.End }

func (s Session) overlaps(o Session) bool {
	return s.begins() < o.ends() && o.begins() < s.ends()
}

// String is how a session is written to a guest.
func (s Session) String() string {
	d, err := time.Parse(dateForm, s.Date)
	if err != nil {
		return s.Date
	}
	return d.Format("Mon 2 Jan 2006") + ", " + s.Start + " to " + s.End
}

// Run is one dated class of a workshop.
type Run struct {
	ID         string    `json:"id"`
	WorkshopID string    `json:"workshopId"`
	Terms      Terms     `json:"terms"`
	Sessions   []Session `json:"sessions"`
	Venue      string    `json:"venue"`
	Cap        int       `json:"cap"`
	Listed     bool      `json:"listed"`
	Cancelled  bool      `json:"cancelled"`
	Log        []Event   `json:"log"`
}

func (r Run) started(now string) bool  { return r.Sessions[0].begins() <= now }
func (r Run) finished(now string) bool { return r.Sessions[len(r.Sessions)-1].ends() <= now }

// Booking states that are stored. Everything finer (awaiting deposit, booked,
// part paid) is worked out from the payments.
const (
	stateActive    = "active" // holds places in the class
	stateWaitlist  = "waitlist"
	stateCancelled = "cancelled"

	came   = "came"
	noShow = "no-show"
)

// Booking is one party in one class.
type Booking struct {
	ID         string  `json:"id"`
	RunID      string  `json:"classId"`
	Name       string  `json:"name"`
	Phone      string  `json:"phone"` // international digits, no plus; may be empty
	Places     int     `json:"places"`
	Price      int64   `json:"priceMinor"`
	Deposit    int64   `json:"depositMinor"`
	State      string  `json:"state"`
	HoldUntil  string  `json:"holdUntil"`
	NeedsReply bool    `json:"needsReply"`
	Attendance string  `json:"attendance"`
	Kept       bool    `json:"kept"`
	Reason     string  `json:"reason"`
	QueuedAt   string  `json:"queuedAt"`
	Log        []Event `json:"log"`
}

// Event is one line of history. At is the computer's clock when it was recorded.
type Event struct {
	At   string `json:"at"`
	What string `json:"what"`
}

// Payment is money the maker has seen move. The list is append-only: a mistake
// is corrected with a reversal that names the entry it cancels.
type Payment struct {
	ID         string `json:"id"`
	BookingID  string `json:"bookingId"`
	Kind       string `json:"kind"` // received, refund, reversal
	Amount     int64  `json:"amountMinor"`
	Method     string `json:"method"`
	Ref        string `json:"ref"`
	Date       string `json:"date"`       // when the money moved, as typed
	RecordedAt string `json:"recordedAt"` // when it was entered here
	Reverses   string `json:"reverses"`
}

// PageRecord remembers what the saved booking page said, so the tool can tell
// when the copy guests are looking at has gone out of date.
type PageRecord struct {
	SavedAt string            `json:"savedAt"`
	Parts   map[string]string `json:"parts"`
}

// New is an empty book.
func New() *Book {
	return &Book{Version: 1, Settings: Settings{Market: India, HoldDays: 2}}
}

// Check refuses a file that reads as JSON but breaks what the rest of the code
// relies on: a class with no session, a party of no one, a negative amount or an
// entry pointing at nothing. Opening such a file would crash the screen or
// count places wrongly, so it is refused instead.
func (b *Book) Check() error {
	if b.Settings.Market != India && b.Settings.Market != Philippines {
		return fmt.Errorf("settings: unknown country %q", b.Settings.Market)
	}
	for _, r := range b.Runs {
		if len(r.Sessions) == 0 || r.Cap < 1 {
			return fmt.Errorf("class %s has no session or no places", r.ID)
		}
	}
	for _, k := range b.Bookings {
		if _, err := b.run(k.RunID); err != nil || k.Places < 1 || k.Price < 0 || k.Deposit < 0 ||
			!slices.Contains([]string{stateActive, stateWaitlist, stateCancelled}, k.State) {
			return fmt.Errorf("booking %s is damaged", k.ID)
		}
	}
	for _, p := range b.Payments {
		if _, err := b.booking(p.BookingID); err != nil || p.Amount <= 0 || !slices.Contains([]string{"received", "refund", "reversal"}, p.Kind) {
			return fmt.Errorf("payment %s is damaged", p.ID)
		}
	}
	return nil
}

// fold is a name with case, spaces and punctuation removed, so "Asha Rao" and
// "asha  rao." are seen as the same guest.
func fold(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || unicode.Is(unicode.M, r) {
			return unicode.ToLower(r)
		}
		return -1
	}, s)
}

// Confirm is a question the maker has to answer before a change goes through.
// It is an error so that nothing is saved until the same request comes back
// with the code in its "yes" list.
type Confirm struct {
	Code    string
	Message string
}

func (c *Confirm) Error() string { return c.Message }

// Env is the clock and the questions the maker has already said yes to.
type Env struct {
	Now time.Time
	Yes []string
}

func (e Env) today() string  { return e.Now.Format(dateForm) }
func (e Env) moment() string { return e.Now.Format(momentForm) }
func (e Env) event(f string, a ...any) Event {
	return Event{At: e.moment(), What: fmt.Sprintf(f, a...)}
}

func (e Env) ask(code, f string, a ...any) error {
	if slices.Contains(e.Yes, code) {
		return nil
	}
	return &Confirm{Code: code, Message: fmt.Sprintf(f, a...)}
}

// ---------- looking things up ----------

func (b *Book) workshop(id string) (*Workshop, error) {
	for i := range b.Workshops {
		if b.Workshops[i].ID == id {
			return &b.Workshops[i], nil
		}
	}
	return nil, fmt.Errorf("there is no workshop %q", id)
}

func (b *Book) run(id string) (*Run, error) {
	for i := range b.Runs {
		if b.Runs[i].ID == id {
			return &b.Runs[i], nil
		}
	}
	return nil, fmt.Errorf("there is no class %q", id)
}

func (b *Book) booking(id string) (*Booking, error) {
	for i := range b.Bookings {
		if b.Bookings[i].ID == id {
			return &b.Bookings[i], nil
		}
	}
	return nil, fmt.Errorf("there is no booking %q", id)
}

func (b *Book) title(r *Run) string {
	w, err := b.workshop(r.WorkshopID)
	if err != nil {
		return r.WorkshopID
	}
	return w.Title
}

// taken counts the places held in a class. An unpaid hold counts until the
// maker releases it: a place is never sold twice because a deadline passed.
func (b *Book) taken(runID string) int {
	n := 0
	for _, k := range b.Bookings {
		if k.RunID == runID && k.State == stateActive {
			n += k.Places
		}
	}
	return n
}

// queue is the waitlist of a class in the order people joined it.
func (b *Book) queue(runID string) []Booking {
	var out []Booking
	for _, k := range b.Bookings {
		if k.RunID == runID && k.State == stateWaitlist {
			out = append(out, k)
		}
	}
	slices.SortStableFunc(out, func(x, y Booking) int { return strings.Compare(x.QueuedAt, y.QueuedAt) })
	return out
}

func (b *Book) reversed(id string) bool {
	return slices.ContainsFunc(b.Payments, func(p Payment) bool { return p.Reverses == id })
}

// paid is the money held for a booking: received less refunded, replayed from
// the payment list every time and never stored.
func (b *Book) paid(bookingID string) int64 {
	var sum int64
	for _, p := range b.Payments {
		if p.BookingID != bookingID || b.reversed(p.ID) {
			continue
		}
		switch p.Kind {
		case "received":
			sum += p.Amount
		case "refund":
			sum -= p.Amount
		}
	}
	return sum
}

func (k Booking) total() int64      { return int64(k.Places) * k.Price }
func (k Booking) depositDue() int64 { return int64(k.Places) * k.Deposit }

// clashes lists the live classes whose sessions overlap these.
func (b *Book) clashes(skip string, sessions []Session) []string {
	var out []string
	for i := range b.Runs {
		r := &b.Runs[i]
		if r.ID == skip || r.Cancelled {
			continue
		}
		for _, mine := range sessions {
			if k := slices.IndexFunc(r.Sessions, mine.overlaps); k >= 0 {
				out = append(out, fmt.Sprintf("%s %s (%s)", r.ID, b.title(r), r.Sessions[k]))
				break
			}
		}
	}
	return out
}

// ---------- reading what was typed ----------

func text(what, s string, max int, required bool) (string, error) {
	s = strings.TrimSpace(s)
	if required && s == "" {
		return "", fmt.Errorf("%s: this cannot be empty", what)
	}
	if len([]rune(s)) > max {
		return "", fmt.Errorf("%s: keep it under %d characters", what, max)
	}
	return s, nil
}

func line(what, s string, required bool) (string, error) {
	return text(what, strings.Join(strings.Fields(s), " "), 120, required)
}

func parseDate(what, s string) (string, error) {
	s = strings.TrimSpace(s)
	if t, err := time.Parse(dateForm, s); err != nil || t.Year() < 2000 || t.Year() > 2100 {
		return "", fmt.Errorf("%s: %q is not a date", what, s)
	}
	return s, nil
}

func parseSessions(in []Session) ([]Session, error) {
	if len(in) == 0 {
		return nil, fmt.Errorf("add at least one session")
	}
	if len(in) > 60 {
		return nil, fmt.Errorf("a class can have at most 60 sessions")
	}
	out := make([]Session, 0, len(in))
	for i, s := range in {
		what := fmt.Sprintf("session %d", i+1)
		date, err := parseDate(what, s.Date)
		if err != nil {
			return nil, err
		}
		for _, clock := range []string{s.Start, s.End} {
			if t, err := time.Parse("15:04", clock); err != nil || t.Format("15:04") != clock {
				return nil, fmt.Errorf("%s needs a start and an end time", what)
			}
		}
		if s.End <= s.Start {
			return nil, fmt.Errorf("%s ends at %s, which is not after it starts at %s", what, s.End, s.Start)
		}
		out = append(out, Session{date, s.Start, s.End})
	}
	slices.SortFunc(out, func(x, y Session) int { return strings.Compare(x.begins(), y.begins()) })
	for i := 1; i < len(out); i++ {
		if out[i-1].overlaps(out[i]) {
			return nil, fmt.Errorf("two sessions of this class overlap: %s, and %s", out[i-1], out[i])
		}
	}
	return out, nil
}

var notDigit = regexp.MustCompile(`[^0-9]`)

// parsePhone turns a typed number into the international digits a wa.me link
// needs. A number without a plus is read as local to the studio's country; a
// visitor from anywhere else must be typed with their + and country code.
func parsePhone(s string, m Market) (string, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return "", nil
	}
	digits := notDigit.ReplaceAllString(s, "")
	if strings.HasPrefix(s, "+") || strings.HasPrefix(s, "00") {
		digits = strings.TrimPrefix(digits, "00")
		for _, code := range []string{"91", "63"} { // +63 0917... is a common slip
			if strings.HasPrefix(digits, code+"0") {
				digits = code + digits[3:]
			}
		}
		if len(digits) < 8 || len(digits) > 15 || digits[0] == '0' {
			return "", fmt.Errorf("%q is not a full international number", s)
		}
	} else {
		code, mobile := "91", "6789"
		if m == Philippines {
			code, mobile = "63", "9"
		}
		if len(digits) == 12 {
			digits = strings.TrimPrefix(digits, code)
		}
		digits = strings.TrimPrefix(digits, "0")
		if len(digits) != 10 || !strings.Contains(mobile, digits[:1]) {
			return "", fmt.Errorf("%q is not a local mobile number. For a visitor from abroad, start with + and the country code", s)
		}
		return code + digits, nil
	}
	return digits, nil
}
