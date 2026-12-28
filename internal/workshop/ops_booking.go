package workshop

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
)

// place checks that n more places can be held in a class by booking self (empty
// for a new one). Every path that takes a place goes through here: a new
// booking, a bigger party, a move, an offer to the waitlist, a restored booking.
func (b *Book) place(r *Run, n int, self string, e Env) error {
	if r.Cancelled {
		return fmt.Errorf("%s is cancelled", r.ID)
	}
	if r.finished(e.moment()) {
		return fmt.Errorf("%s is over", r.ID)
	}
	if r.started(e.moment()) {
		if err := e.ask("started", "%s has already started (%s). Add them anyway?", b.title(r), r.Sessions[0]); err != nil {
			return err
		}
	}
	free := r.Cap - b.taken(r.ID)
	if n > free {
		return fmt.Errorf("%s has %d of %d places left, and this needs %d", r.ID, free, r.Cap, n)
	}
	for _, q := range b.queue(r.ID) {
		if q.ID == self {
			break // nobody ahead of this party fits
		}
		if q.Places <= free {
			return e.ask("queue", "%s (%d) joined the waitlist first, on %s, and would fit. Give the place to someone else?", q.Name, q.Places, q.QueuedAt)
		}
	}
	return nil
}

// hold gives a booking its places at the given terms and a fresh deadline.
func (b *Book) hold(k *Booking, r *Run, e Env) {
	k.State, k.RunID = stateActive, r.ID
	k.NeedsReply, k.Kept, k.Attendance, k.Reason = false, false, "", ""
	b.deadline(k, r, e)
}

func (b *Book) deadline(k *Booking, r *Run, e Env) {
	k.HoldUntil = ""
	if k.Deposit > 0 {
		k.HoldUntil = max(e.today(), min(e.Now.AddDate(0, 0, b.Settings.HoldDays).Format(dateForm), r.Sessions[0].Date))
	}
}

// AddBooking books a party in, or puts it on the waitlist.
type AddBooking struct {
	RunID    string `json:"classId"`
	Name     string `json:"name"`
	Phone    string `json:"phone"`
	Places   int    `json:"places"`
	Waitlist bool   `json:"waitlist"`
}

func (o AddBooking) Apply(b *Book, e Env) error {
	r, err := b.run(o.RunID)
	if err != nil {
		return errors.New("choose a class")
	}
	name, phone, err := b.guest(o.Name, o.Phone, o.Places, r)
	if err != nil {
		return err
	}
	for _, k := range b.Bookings {
		same := (phone != "" && k.Phone == phone) || fold(k.Name) == fold(name)
		if k.RunID == r.ID && same && k.State != stateCancelled {
			if err := e.ask("duplicate", "%s (%s) already has %d places in this class, with the same name or phone number. Add another booking?", k.Name, k.ID, k.Places); err != nil {
				return err
			}
		}
	}
	k := Booking{ID: fmt.Sprintf("B-%d", len(b.Bookings)+1), RunID: r.ID, Name: name, Phone: phone, Places: o.Places, Price: r.Terms.Price, Deposit: r.Terms.Deposit}
	full := o.Places > r.Cap-b.taken(r.ID)
	if full && !o.Waitlist && !r.Cancelled && !r.finished(e.moment()) {
		if err := e.ask("waitlist", "This class has %d of %d places left. Put this party of %d on the waitlist?", r.Cap-b.taken(r.ID), r.Cap, o.Places); err != nil {
			return err
		}
	}
	if full || o.Waitlist {
		if r.Cancelled || r.started(e.moment()) {
			return errors.New("there is no waitlist for a class that has started or is cancelled")
		}
		k.State, k.QueuedAt = stateWaitlist, e.moment()
		k.Log = []Event{e.event("Joined the waitlist for %s, %d places", r.ID, k.Places)}
	} else {
		if err := b.place(r, o.Places, "", e); err != nil {
			return err
		}
		b.hold(&k, r, e)
		k.Log = []Event{e.event("%d places held in %s at %s each", k.Places, r.ID, b.Settings.Market.Format(k.Price))}
	}
	b.Bookings = append(b.Bookings, k)
	return nil
}

func (b *Book) guest(name, phone string, places int, r *Run) (string, string, error) {
	name, err := line("name", name, true)
	if err != nil {
		return "", "", err
	}
	phone, err = parsePhone(phone, b.Settings.Market)
	if err != nil {
		return "", "", err
	}
	if places < 1 || places > r.Cap {
		return "", "", fmt.Errorf("places: choose 1 to %d, the size of this class", r.Cap)
	}
	return name, phone, nil
}

// EditBooking corrects a name or phone number, or changes the party size.
type EditBooking struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Phone  string `json:"phone"`
	Places int    `json:"places"`
}

func (o EditBooking) Apply(b *Book, e Env) error {
	k, r, err := b.open(o.ID)
	if err != nil {
		return err
	}
	name, phone, err := b.guest(o.Name, o.Phone, o.Places, r)
	if err != nil {
		return err
	}
	if o.Places != k.Places {
		if k.Attendance != "" {
			return errors.New("attendance is already marked, so the party size is fixed")
		}
		if o.Places > k.Places && k.State == stateActive {
			if err := b.place(r, o.Places-k.Places, k.ID, e); err != nil {
				return err
			}
		}
		k.Log = append(k.Log, e.event("Places changed from %d to %d", k.Places, o.Places))
		k.Places = o.Places
		if k.State == stateActive {
			b.deadline(k, r, e)
		}
	}
	if name != k.Name || phone != k.Phone {
		k.Log = append(k.Log, e.event("Contact changed. It was: %s %s", k.Name, k.Phone))
	}
	k.Name, k.Phone = name, phone
	return nil
}

// open finds a booking that is not cancelled, with its class.
func (b *Book) open(id string) (*Booking, *Run, error) {
	k, err := b.booking(id)
	if err != nil {
		return nil, nil, err
	}
	r, err := b.run(k.RunID)
	if err != nil {
		return nil, nil, err
	}
	if k.State == stateCancelled {
		return nil, nil, fmt.Errorf("%s is cancelled", k.ID)
	}
	return k, r, nil
}

// OfferPlace takes a party off the waitlist and holds places for it.
type OfferPlace struct {
	ID string `json:"id"`
}

func (o OfferPlace) Apply(b *Book, e Env) error {
	k, r, err := b.open(o.ID)
	if err != nil {
		return err
	}
	if k.State != stateWaitlist {
		return fmt.Errorf("%s is not on the waitlist", k.ID)
	}
	if err := b.place(r, k.Places, k.ID, e); err != nil {
		return err
	}
	b.hold(k, r, e)
	k.Log = append(k.Log, e.event("Taken off the waitlist, places held"))
	return nil
}

// MoveBooking reschedules one party to another class. Its payments go with it.
type MoveBooking struct {
	ID        string `json:"id"`
	RunID     string `json:"classId"`
	KeepPrice bool   `json:"keepPrice"`
}

func (o MoveBooking) Apply(b *Book, e Env) error {
	k, from, err := b.open(o.ID)
	if err != nil {
		return err
	}
	to, err := b.run(o.RunID)
	if err != nil {
		return errors.New("choose the class to move to")
	}
	if to.ID == from.ID {
		return errors.New("they are already in this class")
	}
	if k.Attendance == came {
		return errors.New("this party has already attended")
	}
	if err := b.place(to, k.Places, k.ID, e); err != nil {
		return err
	}
	m, was := b.Settings.Market, k.Price
	if !o.KeepPrice {
		k.Price, k.Deposit = to.Terms.Price, to.Terms.Deposit
	}
	b.hold(k, to, e)
	k.Log = append(k.Log, e.event("Moved from %s to %s. Price per place %s, was %s", from.ID, to.ID, m.Format(k.Price), m.Format(was)))
	return nil
}

// Reasons a booking can end.
const (
	byGuest     = "guest"
	byStudio    = "studio"
	noDeposit   = "no-deposit"
	turnedDates = "new-date"
)

// CancelBooking gives the places back. Money already paid is not touched: it
// waits, visibly, for the maker to refund it or say it is kept.
type CancelBooking struct {
	ID     string `json:"id"`
	Reason string `json:"reason"`
}

func (o CancelBooking) Apply(b *Book, e Env) error {
	k, _, err := b.open(o.ID)
	if err != nil {
		return err
	}
	words := map[string]string{byGuest: "the guest cancelled", byStudio: "the studio cancelled", noDeposit: "the deposit did not come", turnedDates: "the new date does not suit the guest"}[o.Reason]
	if words == "" {
		return errors.New("choose why the booking ends")
	}
	if k.Attendance != "" {
		return errors.New("attendance is already marked for this booking")
	}
	k.State, k.Reason, k.NeedsReply, k.HoldUntil = stateCancelled, o.Reason, false, ""
	k.Log = append(k.Log, e.event("Cancelled: %s", words))
	return nil
}

// RestoreBooking undoes a cancellation if the places are still free.
type RestoreBooking struct {
	ID string `json:"id"`
}

func (o RestoreBooking) Apply(b *Book, e Env) error {
	k, err := b.booking(o.ID)
	if err != nil {
		return err
	}
	r, err := b.run(k.RunID)
	if err != nil {
		return err
	}
	if k.State != stateCancelled {
		return fmt.Errorf("%s is not cancelled", k.ID)
	}
	if err := b.place(r, k.Places, k.ID, e); err != nil {
		return err
	}
	b.hold(k, r, e)
	k.Log = append(k.Log, e.event("Cancellation undone, places held again"))
	return nil
}

// ExtendHold gives a guest longer to pay the deposit.
type ExtendHold struct {
	ID    string `json:"id"`
	Until string `json:"until"`
}

func (o ExtendHold) Apply(b *Book, e Env) error {
	k, r, err := b.open(o.ID)
	if err != nil {
		return err
	}
	if k.State != stateActive || k.Deposit == 0 {
		return errors.New("this booking has no deposit deadline")
	}
	until, err := parseDate("deadline", o.Until)
	if err != nil {
		return err
	}
	if until < e.today() || until > r.Sessions[0].Date {
		return errors.New("the deadline must be from today up to the day of the class")
	}
	k.HoldUntil = until
	k.Log = append(k.Log, e.event("Deposit deadline moved to %s", until))
	return nil
}

// AgreeDates records that a guest has said yes to changed dates.
type AgreeDates struct {
	ID string `json:"id"`
}

func (o AgreeDates) Apply(b *Book, e Env) error {
	k, _, err := b.open(o.ID)
	if err != nil {
		return err
	}
	if !k.NeedsReply {
		return errors.New("there is no date change to agree to")
	}
	k.NeedsReply = false
	k.Log = append(k.Log, e.event("Guest agreed to the new dates or place"))
	return nil
}

// Attend marks a party as having come, or not. Empty clears a wrong mark.
type Attend struct {
	ID    string `json:"id"`
	Value string `json:"value"`
}

func (o Attend) Apply(b *Book, e Env) error {
	k, r, err := b.open(o.ID)
	if err != nil {
		return err
	}
	if o.Value != came && o.Value != noShow && o.Value != "" {
		return fmt.Errorf("%q is not an attendance mark", o.Value)
	}
	if k.State != stateActive || r.Cancelled || !r.started(e.moment()) {
		return errors.New("attendance can be marked once the class has started, for guests who hold a place")
	}
	k.Attendance = o.Value
	k.Log = append(k.Log, e.event("Attendance: %s", map[string]string{came: "came", noShow: "did not come", "": "mark removed"}[o.Value]))
	return nil
}

// NoteSent records that the maker says a prepared message was sent. The tool
// cannot see WhatsApp, so it never records this by itself.
type NoteSent struct {
	ID    string `json:"id"`
	Label string `json:"label"`
}

func (o NoteSent) Apply(b *Book, e Env) error {
	k, err := b.booking(o.ID)
	if err != nil {
		return err
	}
	label, err := line("message", o.Label, true)
	if err != nil {
		return err
	}
	k.Log = append(k.Log, e.event("You marked this message as sent: %s", label))
	return nil
}

// ---------- money ----------

var methods = []string{"upi", "gcash", "cash", "bank", "other"}

// AddPayment records money the maker has seen arrive, or a refund paid out.
type AddPayment struct {
	BookingID string `json:"bookingId"`
	Refund    bool   `json:"refund"`
	Amount    string `json:"amount"`
	Method    string `json:"method"`
	Ref       string `json:"ref"`
	Date      string `json:"date"`
	Seen      bool   `json:"seen"`
}

func (o AddPayment) Apply(b *Book, e Env) error {
	k, err := b.booking(o.BookingID)
	if err != nil {
		return err
	}
	m := b.Settings.Market
	amount, err := parseMoney("amount", o.Amount, false)
	if err != nil {
		return err
	}
	if amount == 0 {
		return errors.New("amount: this must be above nought")
	}
	if !slices.Contains(methods, o.Method) {
		return errors.New("choose how the money was paid")
	}
	ref, err := line("reference", o.Ref, false)
	if err != nil {
		return err
	}
	date, err := parseDate("date", o.Date)
	if err != nil {
		return err
	}
	if date > e.today() {
		return errors.New("the payment date is in the future")
	}
	if !o.Seen {
		return errors.New("tick the box to say you have seen the money yourself. A screenshot from the guest is not proof")
	}
	held := b.paid(k.ID)
	p := Payment{ID: fmt.Sprintf("P-%d", len(b.Payments)+1), BookingID: k.ID, Kind: "received", Amount: amount, Method: o.Method, Ref: ref, Date: date, RecordedAt: e.Now.Format(time.RFC3339)}
	if o.Refund {
		p.Kind = "refund"
		if amount > held {
			return fmt.Errorf("you hold %s for this booking, so you cannot refund %s", m.Format(held), m.Format(amount))
		}
		k.Log = append(k.Log, e.event("Refunded %s", m.Format(amount)))
	} else {
		if ref == "" && (o.Method == "upi" || o.Method == "gcash") {
			return errors.New("type the reference number shown in your own app, so the same payment cannot be counted twice")
		}
		if ref != "" {
			for _, q := range b.Payments {
				if q.Kind == "received" && q.Ref != "" && sameRef(q.Ref, ref) && !b.reversed(q.ID) {
					if err := e.ask("ref", "Reference %s is already recorded against %s for %s. One payment counted twice, or a reused screenshot, looks like this. Record it again?", ref, q.BookingID, m.Format(q.Amount)); err != nil {
						return err
					}
				}
			}
		}
		if k.State != stateActive {
			if err := e.ask("no-place", "%s holds no place in a class. Record the money anyway? You will need to give them a place or refund it.", k.Name); err != nil {
				return err
			}
		} else if held+amount > k.total() {
			if err := e.ask("over", "That is %s more than this booking costs. Record it?", m.Format(held+amount-k.total())); err != nil {
				return err
			}
		}
		k.Kept = false
		k.Log = append(k.Log, e.event("Received %s", m.Format(amount)))
	}
	b.Payments = append(b.Payments, p)
	return nil
}

func sameRef(x, y string) bool {
	clean := func(s string) string { return strings.ToUpper(strings.NewReplacer(" ", "", "-", "").Replace(s)) }
	return clean(x) == clean(y)
}

// ReversePayment cancels an entry typed by mistake. It moves no money.
type ReversePayment struct {
	ID string `json:"id"`
}

func (o ReversePayment) Apply(b *Book, e Env) error {
	i := slices.IndexFunc(b.Payments, func(p Payment) bool { return p.ID == o.ID })
	if i < 0 {
		return fmt.Errorf("there is no payment %q", o.ID)
	}
	p := b.Payments[i]
	if p.Kind == "reversal" || b.reversed(p.ID) {
		return errors.New("this entry is already reversed, or is itself a correction")
	}
	k, err := b.booking(p.BookingID)
	if err != nil {
		return err
	}
	if p.Kind == "received" && b.paid(k.ID) < p.Amount {
		return errors.New("part of this money is recorded as refunded. Reverse the refund first")
	}
	b.Payments = append(b.Payments, Payment{ID: fmt.Sprintf("P-%d", len(b.Payments)+1), BookingID: p.BookingID, Kind: "reversal", Amount: p.Amount, Method: p.Method, Date: e.today(), RecordedAt: e.Now.Format(time.RFC3339), Reverses: p.ID})
	k.Kept = false
	k.Log = append(k.Log, e.event("Corrected: entry %s of %s was a mistake", p.ID, b.Settings.Market.Format(p.Amount)))
	return nil
}

// KeepMoney records the maker's decision not to refund a cancelled booking.
type KeepMoney struct {
	ID string `json:"id"`
}

func (o KeepMoney) Apply(b *Book, e Env) error {
	k, err := b.booking(o.ID)
	if err != nil {
		return err
	}
	r, err := b.run(k.RunID)
	if err != nil {
		return err
	}
	held := b.paid(k.ID)
	if k.State != stateCancelled || held <= 0 || k.Kept {
		return errors.New("there is no money waiting for a decision on this booking")
	}
	if r.Cancelled || k.Reason == byStudio || k.Reason == turnedDates {
		if err := e.ask("own-cancel", "The change came from you, not the guest. Keep their %s all the same?", b.Settings.Market.Format(held)); err != nil {
			return err
		}
	}
	k.Kept = true
	k.Log = append(k.Log, e.event("Kept %s, not refunded", b.Settings.Market.Format(held)))
	return nil
}
