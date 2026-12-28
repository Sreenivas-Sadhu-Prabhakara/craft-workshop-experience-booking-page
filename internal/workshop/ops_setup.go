package workshop

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
)

// Op is one change to the book. Apply either makes the whole change or returns
// an error; the store throws the working copy away on an error.
type Op interface {
	Apply(b *Book, e Env) error
}

// Levels are the skill levels a class can be offered at.
var Levels = []string{"Beginner", "Intermediate", "Advanced", "All levels"}

var vpaShape = regexp.MustCompile(`^[a-zA-Z0-9.\-_]{2,256}@[a-zA-Z][a-zA-Z0-9.\-]{1,63}$`)

// SaveSettings replaces the studio's details.
type SaveSettings struct {
	Studio   string `json:"studio"`
	Market   Market `json:"market"`
	WhatsApp string `json:"whatsapp"`
	UPI      string `json:"upi"`
	GCash    string `json:"gcash"`
	Policy   string `json:"policy"`
	HoldDays int    `json:"holdDays"`
}

func (o SaveSettings) Apply(b *Book, _ Env) error {
	if o.Market != India && o.Market != Philippines {
		return fmt.Errorf("choose India or the Philippines")
	}
	if o.Market != b.Settings.Market && len(b.Workshops) > 0 {
		return errors.New("the country cannot change once workshops exist: their prices would turn from one currency into another. Start a new data file instead")
	}
	studio, err := line("studio name", o.Studio, true)
	if err != nil {
		return err
	}
	phone, err := parsePhone(o.WhatsApp, o.Market)
	if err != nil {
		return fmt.Errorf("your WhatsApp number: %w", err)
	}
	upi := strings.TrimSpace(o.UPI)
	if upi != "" && !vpaShape.MatchString(upi) {
		return fmt.Errorf("%q does not look like a UPI ID, which has the form name@bank", upi)
	}
	gcash, err := parsePhone(o.GCash, Philippines)
	if err != nil || (gcash != "" && (!strings.HasPrefix(gcash, "639") || len(gcash) != 12)) {
		return fmt.Errorf("GCash number: %q is not a Philippine mobile number such as 0917 123 4567", o.GCash)
	}
	policy, err := text("deposit and cancellation terms", o.Policy, 1000, false)
	if err != nil {
		return err
	}
	if o.HoldDays < 1 || o.HoldDays > 30 {
		return errors.New("days to pay the deposit: choose 1 to 30")
	}
	b.Settings = Settings{studio, o.Market, phone, upi, gcash, policy, o.HoldDays}
	return nil
}

// SaveWorkshop adds a workshop, or changes one when ID is set. Amounts arrive
// as typed text and are read exactly.
type SaveWorkshop struct {
	ID       string `json:"id"`
	Title    string `json:"title"`
	Craft    string `json:"craft"`
	Level    string `json:"level"`
	About    string `json:"about"`
	Includes string `json:"includes"`
	Cap      int    `json:"cap"`
	Planned  int    `json:"planned"`
	Kit      []struct {
		Name      string `json:"name"`
		Unit      string `json:"unit"`
		PackCost  string `json:"packCost"`
		PackSize  string `json:"packSize"`
		PerPerson string `json:"perPerson"`
	} `json:"kit"`
	Fixed []struct {
		Name string `json:"name"`
		Cost string `json:"cost"`
	} `json:"fixed"`
	Profit   string `json:"profit"`
	TaxPct   string `json:"taxPct"`
	RoundTo  int64  `json:"roundTo"` // whole rupees or pesos
	OwnPrice string `json:"ownPrice"`
	Deposit  string `json:"deposit"`
}

// parse reads the form. With figuresOnly it ignores a missing title, so the
// price can be shown while the form is still being filled in.
func (o SaveWorkshop) parse(figuresOnly bool) (Workshop, error) {
	w := Workshop{ID: o.ID, Level: o.Level, Cap: o.Cap, Planned: o.Planned, Kit: []KitItem{}, Fixed: []FixedCost{}}
	var err error
	if !figuresOnly {
		if w.Title, err = line("title", o.Title, true); err != nil {
			return w, err
		}
		if w.Craft, err = line("craft", o.Craft, false); err != nil {
			return w, err
		}
		if w.About, err = text("description", o.About, 2000, false); err != nil {
			return w, err
		}
		if w.Includes, err = text("what is included", o.Includes, 1000, false); err != nil {
			return w, err
		}
		if !slices.Contains(Levels, o.Level) {
			return w, errors.New("choose a skill level")
		}
	}
	if o.Cap < 1 || o.Cap > 200 {
		return w, errors.New("largest group: choose 1 to 200 people")
	}
	if o.Planned < 1 || o.Planned > o.Cap {
		return w, fmt.Errorf("group you plan on: choose 1 to %d, the largest group", o.Cap)
	}
	if len(o.Kit) > 60 || len(o.Fixed) > 30 {
		return w, errors.New("that is too many cost lines: 60 materials and 30 class costs at most")
	}
	for i, k := range o.Kit {
		item := KitItem{}
		if item.Name, err = line(fmt.Sprintf("material %d", i+1), k.Name, true); err != nil {
			return w, err
		}
		if item.Unit, err = line(item.Name+", unit", k.Unit, false); err != nil {
			return w, err
		}
		if item.PackCost, err = parseMoney(item.Name+", pack cost", k.PackCost, false); err != nil {
			return w, err
		}
		if item.PackSize, err = parseScaled(item.Name+", pack size", k.PackSize, 3); err != nil {
			return w, err
		}
		if item.PerPerson, err = parseScaled(item.Name+", used per person", k.PerPerson, 3); err != nil {
			return w, err
		}
		if item.PackSize == 0 || item.PerPerson == 0 {
			return w, fmt.Errorf("%s: pack size and use per person must be above nought", item.Name)
		}
		if item.Cost() > maxAmount {
			return w, fmt.Errorf("%s: the cost per person is too large. Check that both amounts use the same unit", item.Name)
		}
		w.Kit = append(w.Kit, item)
	}
	for i, f := range o.Fixed {
		cost := FixedCost{}
		if cost.Name, err = line(fmt.Sprintf("class cost %d", i+1), f.Name, true); err != nil {
			return w, err
		}
		if cost.Cost, err = parseMoney(cost.Name, f.Cost, false); err != nil {
			return w, err
		}
		w.Fixed = append(w.Fixed, cost)
	}
	if w.Profit, err = parseMoney("profit per person", o.Profit, true); err != nil {
		return w, err
	}
	if w.TaxBps, err = parseMoney("tax inside the price", o.TaxPct, true); err != nil {
		return w, err
	}
	if w.TaxBps > 10000 {
		return w, errors.New("tax inside the price: 100% at most")
	}
	if !slices.Contains([]int64{1, 5, 10, 50, 100}, o.RoundTo) {
		return w, errors.New("round the price up to 1, 5, 10, 50 or 100")
	}
	w.RoundTo = o.RoundTo * 100
	if w.OwnPrice, err = parseMoney("your own price", o.OwnPrice, true); err != nil {
		return w, err
	}
	if w.Deposit, err = parseMoney("deposit", o.Deposit, true); err != nil {
		return w, err
	}
	if w.price(India).Calculated > maxAmount {
		return w, errors.New("the price comes out too large. Check the costs")
	}
	return w, nil
}

// Quote prices a half-filled form without saving anything.
func (o SaveWorkshop) Quote(m Market) (Pricing, error) {
	w, err := o.parse(true)
	if err != nil {
		return Pricing{}, err
	}
	return w.price(m), nil
}

func (o SaveWorkshop) Apply(b *Book, e Env) error {
	w, err := o.parse(false)
	if err != nil {
		return err
	}
	m := b.Settings.Market
	p := w.price(m)
	if p.Price == 0 {
		return errors.New("the price is nought. Add your costs, or type a price")
	}
	if w.Deposit > p.Price {
		return fmt.Errorf("the deposit (%s) is more than the price (%s)", m.Format(w.Deposit), m.Format(p.Price))
	}
	if p.BreakEven == 0 || p.BreakEven > w.Cap {
		if err := e.ask("loss", "At %s this workshop loses money even when full. Save it anyway?", m.Format(p.Price)); err != nil {
			return err
		}
	}
	if o.ID == "" {
		w.ID = fmt.Sprintf("W-%d", len(b.Workshops)+1)
		b.Workshops = append(b.Workshops, w)
		return nil
	}
	old, err := b.workshop(o.ID)
	if err != nil {
		return err
	}
	w.Archived = old.Archived
	*old = w
	return nil
}

// ArchiveWorkshop hides a workshop from the list of things to schedule, or
// brings it back. Classes already published keep running.
type ArchiveWorkshop struct {
	ID       string `json:"id"`
	Archived bool   `json:"archived"`
}

func (o ArchiveWorkshop) Apply(b *Book, _ Env) error {
	w, err := b.workshop(o.ID)
	if err != nil {
		return err
	}
	w.Archived = o.Archived
	return nil
}

// AddRun publishes a dated class.
type AddRun struct {
	WorkshopID string    `json:"workshopId"`
	Sessions   []Session `json:"sessions"`
	Venue      string    `json:"venue"`
	Cap        int       `json:"cap"`
	Listed     bool      `json:"listed"`
}

func (o AddRun) Apply(b *Book, e Env) error {
	w, err := b.workshop(o.WorkshopID)
	if err != nil {
		return errors.New("choose a workshop")
	}
	if w.Archived {
		return fmt.Errorf("%s is put away. Bring it back before scheduling it", w.Title)
	}
	sessions, venue, err := b.checkRun("", w, o.Sessions, o.Venue, o.Cap, e)
	if err != nil {
		return err
	}
	if sessions[0].begins() <= e.moment() {
		return fmt.Errorf("the first session (%s) has already started", sessions[0])
	}
	m, t := b.Settings.Market, w.terms(b.Settings.Market)
	if t.result(o.Cap) < 0 {
		if err := e.ask("loss", "With %d places at %s each, this class loses %s even when full. Publish it anyway?",
			o.Cap, m.Format(t.Price), m.Format(-t.result(o.Cap))); err != nil {
			return err
		}
	}
	r := Run{ID: fmt.Sprintf("C-%d", len(b.Runs)+1), WorkshopID: w.ID, Terms: t, Sessions: sessions, Venue: venue, Cap: o.Cap, Listed: o.Listed}
	r.Log = []Event{e.event("Published with %d places at %s", o.Cap, m.Format(t.Price))}
	b.Runs = append(b.Runs, r)
	return nil
}

// checkRun is what a new class and a changed one must both satisfy.
func (b *Book) checkRun(id string, w *Workshop, in []Session, place string, seats int, e Env) ([]Session, string, error) {
	sessions, err := parseSessions(in)
	if err != nil {
		return nil, "", err
	}
	venue, err := line("place", place, true)
	if err != nil {
		return nil, "", err
	}
	if seats < 1 || seats > w.Cap {
		return nil, "", fmt.Errorf("places: choose 1 to %d, the largest group for %s", w.Cap, w.Title)
	}
	if hits := b.clashes(id, sessions); len(hits) > 0 {
		if err := e.ask("clash", "This overlaps with %s. Go ahead only if there is a second teacher and enough space.", strings.Join(hits, ", and ")); err != nil {
			return nil, "", err
		}
	}
	return sessions, venue, nil
}

// ChangeRun moves a class to other dates or another place, or changes its size.
// Guests agreed to the old date, not the new one, so each of them goes back to
// "has not agreed" until the maker hears from them.
type ChangeRun struct {
	ID       string    `json:"id"`
	Sessions []Session `json:"sessions"`
	Venue    string    `json:"venue"`
	Cap      int       `json:"cap"`
	Listed   bool      `json:"listed"`
}

func (o ChangeRun) Apply(b *Book, e Env) error {
	r, err := b.run(o.ID)
	if err != nil {
		return err
	}
	if r.Cancelled {
		return errors.New("this class is cancelled")
	}
	w, err := b.workshop(r.WorkshopID)
	if err != nil {
		return err
	}
	limit := *w
	limit.Cap = max(w.Cap, r.Cap) // a class published under a larger limit may keep it
	sessions, err := parseSessions(o.Sessions)
	if err != nil {
		return err
	}
	venue, _ := line("place", o.Venue, false)
	moved := !slices.Equal(sessions, r.Sessions)
	if moved {
		if len(sessions) != len(r.Sessions) {
			if err := e.ask("sessions", "This class was sold as %d sessions and would now have %d. Go ahead?", len(r.Sessions), len(sessions)); err != nil {
				return err
			}
		}
		for i, s := range r.Sessions {
			if s.begins() <= e.moment() && (i >= len(sessions) || sessions[i] != s) {
				return fmt.Errorf("session %d (%s) has already started and cannot move", i+1, s)
			}
		}
		for _, s := range sessions {
			if s.begins() <= e.moment() && !slices.Contains(r.Sessions, s) {
				return fmt.Errorf("the new time %s has already passed", s)
			}
		}
	}
	if moved || venue != r.Venue || o.Cap != r.Cap {
		if _, _, err := b.checkRun(r.ID, &limit, sessions, venue, o.Cap, e); err != nil {
			return err
		}
	}
	if n := b.taken(r.ID); o.Cap < n {
		return fmt.Errorf("%d places are already held, so the class cannot shrink to %d. Move or cancel a booking first", n, o.Cap)
	}
	if moved || venue != r.Venue {
		var before []string
		for _, s := range r.Sessions {
			before = append(before, s.String())
		}
		r.Log = append(r.Log, e.event("Changed. It was: %s, at %s", strings.Join(before, "; "), r.Venue))
		for i := range b.Bookings {
			k := &b.Bookings[i]
			if k.RunID == r.ID && k.State == stateActive {
				k.NeedsReply = true
				k.HoldUntil = min(k.HoldUntil, sessions[0].Date)
				k.Log = append(k.Log, e.event("Class dates or place changed. Waiting to hear if the guest agrees"))
			}
		}
	}
	if o.Cap != r.Cap {
		r.Log = append(r.Log, e.event("Places changed from %d to %d", r.Cap, o.Cap))
	}
	r.Sessions, r.Venue, r.Cap, r.Listed = sessions, venue, o.Cap, o.Listed
	return nil
}

// CancelRun calls a class off. Its bookings stay, each needing to be moved or
// refunded, so nobody's money is forgotten.
type CancelRun struct {
	ID string `json:"id"`
}

func (o CancelRun) Apply(b *Book, e Env) error {
	r, err := b.run(o.ID)
	if err != nil {
		return err
	}
	if r.Cancelled {
		return errors.New("this class is already cancelled")
	}
	if r.finished(e.moment()) {
		return errors.New("this class is over")
	}
	if err := e.ask("cancel-class", "Cancel %s, %s? %d places are held. Each booking will need moving or refunding. A cancelled class cannot be brought back.", b.title(r), r.Sessions[0], b.taken(r.ID)); err != nil {
		return err
	}
	r.Cancelled = true
	r.Log = append(r.Log, e.event("Cancelled"))
	return nil
}
