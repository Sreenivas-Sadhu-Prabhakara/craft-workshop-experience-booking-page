package workshop

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"
)

// The clock in every test: Monday 4 January 2027, 10:00.
var clock = time.Date(2027, 1, 4, 10, 0, 0, 0, time.Local)

type rig struct {
	*testing.T
	b   *Book
	now time.Time
}

// pottery is the worked example of the docs page. By hand, per guest:
//
//	clay   450.00 x 1.5 / 10  = 67.50
//	glaze  600.00 x 40 / 500  = 48.00
//	box     35.00             = 35.00   kit 150.50
//	whole class 900 + 600 + 1800 = 3300, / 6 planned = 550.00
//	profit 300.00  ->  1000.50  -> rounded up to 10  = 1010.00
//	each guest adds 1010 - 150.50 = 859.50; 3300 / 859.50 = 3.84 -> 4 guests
const pottery = `{"title":"Wheel pottery","craft":"Pottery","level":"Beginner","cap":8,"planned":6,
 "kit":[{"name":"Clay","unit":"kg","packCost":"450","packSize":"10","perPerson":"1.5"},
        {"name":"Glaze","unit":"g","packCost":"600","packSize":"500","perPerson":"40"},
        {"name":"Box","unit":"piece","packCost":"35","packSize":"1","perPerson":"1"}],
 "fixed":[{"name":"Kiln","cost":"900"},{"name":"Helper","cost":"600"},{"name":"My time","cost":"1800"}],
 "profit":"300","taxPct":"","roundTo":10,"ownPrice":"","deposit":"400"}`

func form(t *testing.T, js string) SaveWorkshop {
	t.Helper()
	var f SaveWorkshop
	if err := json.Unmarshal([]byte(js), &f); err != nil {
		t.Fatal(err)
	}
	return f
}

func setup(t *testing.T) *rig {
	g := &rig{t, New(), clock}
	g.ok(SaveSettings{Studio: "Mitti Studio", Market: India, WhatsApp: "98765 43210", UPI: "mitti@okbank", HoldDays: 2})
	g.ok(form(t, pottery))
	return g
}

func (g *rig) try(op Op, yes ...string) error {
	// Work on a copy as the store does, so a refused change leaves no trace.
	raw, _ := json.Marshal(g.b)
	next := &Book{}
	if err := json.Unmarshal(raw, next); err != nil {
		g.Fatal(err)
	}
	err := op.Apply(next, Env{Now: g.now, Yes: yes})
	if err == nil {
		g.b = next
	}
	return err
}

func (g *rig) ok(op Op, yes ...string) {
	g.Helper()
	if err := g.try(op, yes...); err != nil {
		g.Fatalf("%T: %v", op, err)
	}
}

func (g *rig) refused(want string, op Op, yes ...string) {
	g.Helper()
	if err := g.try(op, yes...); err == nil || !strings.Contains(err.Error(), want) {
		g.Fatalf("%T: got %v, want an error containing %q", op, err, want)
	}
}

func (g *rig) asks(code string, op Op, yes ...string) {
	g.Helper()
	var c *Confirm
	if err := g.try(op, yes...); !errors.As(err, &c) || c.Code != code {
		g.Fatalf("%T: got %v, want the question %q", op, err, code)
	}
}

func on(date string) []Session { return []Session{{date, "10:00", "13:00"}} }

func (g *rig) class(cap int, s ...Session) string {
	g.Helper()
	g.ok(AddRun{WorkshopID: "W-1", Sessions: s, Venue: "Studio", Cap: cap, Listed: true}, "loss")
	return g.b.Runs[len(g.b.Runs)-1].ID
}

func (g *rig) book(run, name string, places int, yes ...string) string {
	g.Helper()
	g.ok(AddBooking{RunID: run, Name: name, Places: places}, yes...)
	return g.b.Bookings[len(g.b.Bookings)-1].ID
}

func (g *rig) pay(id, amount, ref string) {
	g.Helper()
	g.ok(AddPayment{BookingID: id, Amount: amount, Method: "upi", Ref: ref, Date: "2027-01-04", Seen: true})
}

func (g *rig) see(id string) BookingView {
	g.Helper()
	k, err := g.b.booking(id)
	if err != nil {
		g.Fatal(err)
	}
	r, _ := g.b.run(k.RunID)
	return g.b.bookingView(*k, r, Env{Now: g.now})
}

func (g *rig) seeRun(id string) RunView {
	g.Helper()
	r, err := g.b.run(id)
	if err != nil {
		g.Fatal(err)
	}
	return g.b.runView(*r, Env{Now: g.now})
}

func (g *rig) todo() string {
	var out []string
	for _, t := range g.b.Look(Env{Now: g.now}).Todo {
		out = append(out, t.Kind+":"+t.BookingID)
	}
	return strings.Join(out, " ")
}

// ---------- hazard 1: a class that loses money looks fine ----------

func TestPriceMatchesHandCalculation(t *testing.T) {
	p, err := form(t, pottery).Quote(India)
	if err != nil {
		t.Fatal(err)
	}
	got := []int64{p.KitLines[0], p.KitLines[1], p.KitLines[2], p.Kit, p.Fixed, p.FixedShare, p.BeforeTax, p.Price, int64(p.BreakEven)}
	want := []int64{6750, 4800, 3500, 15050, 330000, 55000, 100050, 101000, 4}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("figure %d is %d, want %d", i, got[i], want[i])
		}
	}
	// 3 guests: 3 x 859.50 - 3300 = -721.50. 4: +138. 6: 1857. 8: 3576.
	results := map[int]int64{1: -244050, 3: -72150, 4: 13800, 6: 185700, 8: 357600}
	if len(p.Outcomes) != len(results) {
		t.Errorf("outcomes %v", p.Outcomes)
	}
	for _, o := range p.Outcomes {
		if results[o.People] != o.Result {
			t.Errorf("%d guests: %d, want %d", o.People, o.Result, results[o.People])
		}
	}
	if len(p.Warnings) != 0 {
		t.Errorf("unexpected warnings %v", p.Warnings)
	}
}

func TestCostsRoundUp(t *testing.T) {
	// 100.00 for a pack of 3 is 33.333..., never 33.33.
	if got := (KitItem{PackCost: 10000, PackSize: 3000, PerPerson: 1000}).Cost(); got != 3334 {
		t.Errorf("a third of 100.00 costs %d, want 3334", got)
	}
}

func TestTaxInsideThePriceIsNotProfit(t *testing.T) {
	f := form(t, pottery)
	f.TaxPct = "18"
	p, _ := f.Quote(India)
	// 1000.50 x 1.18 = 1180.59 -> 1190. Tax inside 1190 x 18/118 = 181.5254 -> 181.53.
	if p.Price != 119000 || p.Tax != 18153 || p.Net != 100847 {
		t.Errorf("price %d tax %d net %d", p.Price, p.Tax, p.Net)
	}
	f.OwnPrice = "1010" // the untaxed price, now with tax inside it
	p, _ = f.Quote(India)
	// 1010 - 154.07 tax - 150.50 kit = 705.43; 3300 / 705.43 = 4.68 -> 5
	if p.Tax != 15407 || p.BreakEven != 5 {
		t.Errorf("tax %d break-even %d", p.Tax, p.BreakEven)
	}
}

func TestLossIsNeverSilent(t *testing.T) {
	g := setup(t)
	f := form(t, pottery)
	f.OwnPrice = "150" // less than the kit
	p, _ := f.Quote(India)
	if p.BreakEven != 0 || !strings.Contains(strings.Join(p.Warnings, " "), "loses money however many") {
		t.Errorf("break-even %d, warnings %v", p.BreakEven, p.Warnings)
	}
	f.Deposit = "100"
	g.asks("loss", f)
	// Six people were planned; a class of three can never cover the costs.
	g.asks("loss", AddRun{WorkshopID: "W-1", Sessions: on("2027-01-09"), Venue: "Studio", Cap: 3})

	c := g.class(8, on("2027-01-09")...)
	for i, n := range []string{"Asha", "Ben", "Chitra", "Dev"} {
		k := g.book(c, n, 1)
		if i < 2 {
			g.pay(k, "400", "R"+n)
		}
	}
	r := g.seeRun(c)
	// Two with deposits in: 2 x 859.50 - 3300. Four held: +138.
	if r.ResultBooked != -158100 || r.ResultHeld != 13800 || r.Booked != 2 {
		t.Errorf("booked %d gives %d, held gives %d", r.Booked, r.ResultBooked, r.ResultHeld)
	}
	if !strings.Contains(g.todo(), "loss:") {
		t.Errorf("no loss warning five days before: %s", g.todo())
	}
}

func TestNoShowPaysOnlyWhatWasPaid(t *testing.T) {
	g := setup(t)
	c := g.class(8, on("2027-01-05")...)
	k := g.book(c, "Asha", 2)
	g.pay(k, "800", "R1")
	g.refused("once the class has started", Attend{k, noShow})
	g.now = clock.AddDate(0, 0, 1).Add(5 * time.Hour)
	g.ok(Attend{k, noShow})
	r := g.seeRun(c)
	// 800 kept - 2 kits at 150.50 - 3300 = -2801
	if r.ResultBooked != -280100 || r.ToCollect != 0 || g.see(k).Status != StNoShow {
		t.Errorf("result %d, to collect %d", r.ResultBooked, r.ToCollect)
	}
}

func TestPublishedClassKeepsItsFigures(t *testing.T) {
	g := setup(t)
	c := g.class(8, on("2027-01-09")...)
	k := g.book(c, "Asha", 1)
	f := form(t, pottery)
	f.ID, f.OwnPrice = "W-1", "1500"
	f.Kit[0].PackCost = "900"
	g.ok(f)
	r := g.seeRun(c)
	if r.Terms.Price != 101000 || g.see(k).Total != 101000 {
		t.Error("changing the workshop changed a class people had booked")
	}
	if r.PriceNow != 150000 || r.KitNow != 21800 {
		t.Errorf("the class does not show that costs moved: %d %d", r.PriceNow, r.KitNow)
	}
}

// ---------- hazard 2: more people than places ----------

func TestEveryPathToAPlaceIsCapped(t *testing.T) {
	g := setup(t)
	a, z := g.class(4, on("2027-01-09")...), g.class(4, on("2027-01-10")...)
	k1 := g.book(a, "Asha", 2)
	k2 := g.book(a, "Ben", 1)
	other := g.book(z, "Zoya", 2)

	g.asks("waitlist", AddBooking{RunID: a, Name: "Chitra", Places: 2})
	wait := g.book(a, "Chitra", 2, "waitlist")
	if g.see(wait).Status != StWaitlist || g.seeRun(a).Free != 1 {
		t.Fatal("a waitlisted party must hold no place")
	}
	g.refused("1 of 4 places left", EditBooking{ID: k1, Name: "Asha", Places: 4})
	g.refused("1 of 4 places left", MoveBooking{ID: other, RunID: a})
	g.refused("1 of 4 places left", OfferPlace{wait})
	g.refused("choose 1 to 4", AddBooking{RunID: a, Name: "Coach party", Places: 5})
	g.refused("already held", ChangeRun{ID: a, Sessions: on("2027-01-09"), Venue: "Studio", Cap: 2, Listed: true})

	g.ok(CancelBooking{k2, byGuest})
	g.ok(OfferPlace{wait})
	g.refused("0 of 4 places left", RestoreBooking{k2})
	if r := g.seeRun(a); r.Taken != 4 || r.Free != 0 {
		t.Errorf("taken %d free %d", r.Taken, r.Free)
	}
}

func TestUnpaidHoldKeepsItsPlaceUntilReleased(t *testing.T) {
	g := setup(t)
	c := g.class(2, on("2027-01-20")...)
	k := g.book(c, "Asha", 2)
	if g.see(k).HoldUntil != "2027-01-06" {
		t.Errorf("deadline %s", g.see(k).HoldUntil)
	}
	g.now = clock.AddDate(0, 0, 2)
	if g.see(k).Overdue {
		t.Error("overdue on the last day itself")
	}
	g.now = clock.AddDate(0, 0, 3)
	if !g.see(k).Overdue || !strings.Contains(g.todo(), "deposit:"+k) {
		t.Error("a missed deadline is not shown")
	}
	g.asks("waitlist", AddBooking{RunID: c, Name: "Ben", Places: 1})
	g.ok(ExtendHold{k, "2027-01-08"})
	if g.see(k).Overdue {
		t.Error("still overdue after extending")
	}
}

func TestWaitlistGoesInOrder(t *testing.T) {
	g := setup(t)
	c := g.class(4, on("2027-01-09")...)
	full := g.book(c, "Asha", 2)
	g.book(c, "Ben", 2)
	big := g.book(c, "Chitra", 3, "waitlist")
	g.now = g.now.Add(time.Minute)
	small := g.book(c, "Dev", 1, "waitlist")
	last := g.book(c, "Esha", 1, "waitlist")
	g.ok(CancelBooking{full, byGuest})
	// Two places free: Chitra needs three, so Dev is next, not Esha.
	if g.see(big).CanOffer || !strings.Contains(g.todo(), "offer:"+small) {
		t.Errorf("wrong party offered: %s", g.todo())
	}
	g.asks("queue", OfferPlace{last})
	g.asks("queue", AddBooking{RunID: c, Name: "Stranger", Places: 1})
	g.ok(OfferPlace{small})
	g.ok(OfferPlace{last})
}

// ---------- hazard 3: money that was asked for looks like money received ----------

func TestAskingIsNotReceiving(t *testing.T) {
	g := setup(t)
	k := g.book(g.class(8, on("2027-01-09")...), "Asha", 2)
	v := g.see(k)
	if v.Status != StAwaiting || v.Paid != 0 || v.DepositShort != 80000 {
		t.Errorf("%s, paid %d, short %d", v.Status, v.Paid, v.DepositShort)
	}
	g.ok(NoteSent{k, v.Messages[0].Label})
	if g.see(k).Status != StAwaiting {
		t.Error("sending a message changed the status")
	}
	p := AddPayment{BookingID: k, Amount: "400", Method: "upi", Ref: "4123 0000 1111", Date: "2027-01-04"}
	g.refused("seen the money yourself", p)
	p.Seen = true
	g.ok(p)
	if v := g.see(k); v.Status != StPart || v.DepositShort != 40000 {
		t.Errorf("half a deposit gives %s", v.Status)
	}
	p.Ref = "412300001111"
	g.asks("ref", p) // the same transfer typed again
	p.Method = "bank"
	g.asks("ref", p)
	p.Method, p.Ref = "upi", ""
	g.refused("type the reference", p)
	g.pay(k, "400", "R2")
	if g.see(k).Status != StBooked {
		t.Error("full deposit is not booked")
	}
	g.ok(ReversePayment{"P-2"})
	if v := g.see(k); v.Status != StPart || v.Paid != 40000 || len(v.Payments) != 3 {
		t.Errorf("after a correction: %s %d %d", v.Status, v.Paid, len(v.Payments))
	}
	g.refused("already reversed", ReversePayment{"P-2"})
	p.Ref, p.Date = "R9", "2027-01-05"
	g.refused("future", p)
}

// ---------- hazard 4: two classes at once ----------

func TestClashesAcrossSessions(t *testing.T) {
	g := setup(t)
	c := g.class(8, Session{"2027-01-09", "10:00", "13:00"}, Session{"2027-01-16", "10:00", "13:00"})
	add := func(s ...Session) AddRun { return AddRun{WorkshopID: "W-1", Sessions: s, Venue: "Studio", Cap: 8} }
	g.asks("clash", add(Session{"2027-01-16", "12:59", "15:00"})) // hits the second session
	g.ok(add(Session{"2027-01-16", "13:00", "15:00"}))            // back to back is fine
	other := "C-2"
	g.asks("clash", ChangeRun{ID: other, Sessions: []Session{{"2027-01-09", "09:00", "17:00"}}, Venue: "Studio", Cap: 8})
	g.ok(ChangeRun{ID: other, Sessions: []Session{{"2027-01-09", "09:00", "17:00"}}, Venue: "Studio", Cap: 8}, "clash")
	if r := g.seeRun(c); len(r.Clashes) != 1 || !strings.Contains(r.Clashes[0], other) {
		t.Errorf("an accepted clash must stay visible: %v", r.Clashes)
	}
	g.refused("overlap", add(Session{"2027-02-01", "10:00", "13:00"}, Session{"2027-02-01", "12:00", "14:00"}))
	g.refused("not after", add(Session{"2027-02-01", "13:00", "10:00"}))
	g.refused("already started", add(Session{"2027-01-04", "09:00", "12:00"}))
	g.refused("not a date", add(Session{"2027-02-30", "10:00", "12:00"}))
	g.ok(CancelRun{other}, "cancel-class")
	g.ok(add(Session{"2027-01-09", "14:00", "17:00"})) // a cancelled class blocks nothing
}

// ---------- hazard 5: guests who never agreed to the new date ----------

func TestChangedDatesNeedEachGuestsAnswer(t *testing.T) {
	g := setup(t)
	two := []Session{{"2027-01-09", "10:00", "13:00"}, {"2027-01-16", "10:00", "13:00"}}
	c := g.class(8, two...)
	k := g.book(c, "Asha", 1)
	g.pay(k, "400", "R1")
	same := ChangeRun{ID: c, Sessions: two, Venue: "Studio", Cap: 7, Listed: true}
	g.ok(same)
	if g.see(k).NeedsReply {
		t.Error("changing only the size asked guests to agree")
	}
	later := ChangeRun{ID: c, Sessions: []Session{two[0], {"2027-01-23", "10:00", "13:00"}}, Venue: "Studio", Cap: 7, Listed: true}
	g.ok(later)
	v := g.see(k)
	if !v.NeedsReply || !strings.Contains(g.todo(), "reply:"+k) || v.Messages[0].Label != "Date or place changed" || !strings.Contains(v.Messages[0].Text, "23 Jan 2027") {
		t.Errorf("no answer asked for: %+v", v.Messages)
	}
	if v.Paid != 40000 || v.Status != StBooked {
		t.Error("the money moved")
	}
	g.ok(AgreeDates{k})
	if g.see(k).NeedsReply {
		t.Error("still waiting after agreeing")
	}
	// Once the first session has begun it is fixed, the second may still move.
	g.now = clock.AddDate(0, 0, 5).Add(time.Hour)
	g.refused("cannot move", ChangeRun{ID: c, Sessions: []Session{{"2027-01-10", "10:00", "13:00"}, later.Sessions[1]}, Venue: "Studio", Cap: 7})
	g.asks("sessions", ChangeRun{ID: c, Sessions: later.Sessions[:1], Venue: "Studio", Cap: 7})
	g.ok(ChangeRun{ID: c, Sessions: two, Venue: "Studio", Cap: 7, Listed: true})
}

func TestMovingAPartyTakesItsMoney(t *testing.T) {
	g := setup(t)
	a := g.class(4, on("2027-01-09")...)
	k := g.book(a, "Asha", 2)
	g.pay(k, "800", "R1")
	f := form(t, pottery)
	f.ID, f.OwnPrice, f.Deposit = "W-1", "1200", "500"
	g.ok(f)
	z := g.class(4, on("2027-01-10")...)
	kept := *g
	g.ok(MoveBooking{ID: k, RunID: z})
	v := g.see(k)
	// 2 x 1200 - 800 = 1600 left; the deposit is now 1000, so 200 is short.
	if v.Balance != 160000 || v.DepositShort != 20000 || v.Status != StPart {
		t.Errorf("balance %d short %d %s", v.Balance, v.DepositShort, v.Status)
	}
	if g.seeRun(a).Received != 0 || g.seeRun(z).Received != 80000 || g.seeRun(a).Taken != 0 {
		t.Error("money or places left behind")
	}
	kept.ok(MoveBooking{ID: k, RunID: z, KeepPrice: true})
	if v := kept.see(k); v.Balance != 122000 || v.Status != StBooked {
		t.Errorf("old price kept: balance %d %s", v.Balance, v.Status)
	}
}

// ---------- hazard 6: a cancelled booking's money vanishes ----------

func TestMoneyOfCancelledBookingsStaysVisible(t *testing.T) {
	g := setup(t)
	c := g.class(8, on("2027-01-09")...)
	k, k2 := g.book(c, "Asha", 1), g.book(c, "Ben", 1)
	g.pay(k, "400", "R1")
	g.pay(k2, "400", "R2")
	g.ok(CancelBooking{k, byGuest})
	if g.see(k).ToSettle != 40000 || !strings.Contains(g.todo(), "money:"+k) {
		t.Error("the deposit of a cancelled booking is not listed")
	}
	refund := AddPayment{BookingID: k, Refund: true, Amount: "400.01", Method: "upi", Date: "2027-01-04", Seen: true}
	g.refused("cannot refund", refund)
	refund.Amount = "150"
	g.ok(refund)
	g.refused("Reverse the refund first", ReversePayment{"P-1"})
	g.ok(KeepMoney{k})
	if v := g.see(k); v.ToSettle != 0 || v.Paid != 25000 {
		t.Errorf("settle %d paid %d", v.ToSettle, v.Paid)
	}
	g.ok(CancelRun{c}, "cancel-class")
	if v := g.see(k2); v.ToSettle != 40000 || !strings.Contains(g.todo(), "move:"+k2) || v.Messages[0].Label != "Class cancelled" {
		t.Error("a cancelled class forgot a guest")
	}
	g.ok(CancelBooking{k2, byStudio})
	g.asks("own-cancel", KeepMoney{k2})
	// Money that arrives after the place is gone is recorded, and shows as owed.
	late := AddPayment{BookingID: k, Amount: "400", Method: "cash", Date: "2027-01-04", Seen: true}
	g.asks("no-place", late)
	g.ok(late, "no-place")
	if g.see(k).ToSettle != 65000 {
		t.Errorf("late money: %d", g.see(k).ToSettle)
	}
}

// ---------- hazard 7: the page guests see is out of date ----------

func (g *rig) page() string {
	g.Helper()
	var b strings.Builder
	if err := g.b.WritePage(&b, Env{Now: g.now}); err != nil {
		g.Fatal(err)
	}
	return b.String()
}

func TestPageGoesStaleAndSaysSo(t *testing.T) {
	g := setup(t)
	a, z := g.class(4, on("2027-01-09")...), g.class(4, on("2027-01-10")...)
	stale := func() bool { return g.b.pageView(Env{Now: g.now}).Stale }
	if stale() {
		t.Error("stale before it was ever saved")
	}
	g.ok(PageSaved{})
	if stale() {
		t.Error("stale straight after saving")
	}
	k := g.book(a, "Asha <b>", 3)
	if !stale() || !strings.Contains(g.todo(), "page:") {
		t.Error("a booking did not make the page stale")
	}
	g.ok(PageSaved{})
	g.pay(k, "400", "R1")
	if stale() {
		t.Error("a payment changes nothing a guest reads")
	}
	h := g.page()
	if !strings.Contains(h, "1 of 4 places left") || !strings.Contains(h, "4 Jan 2027, 10:00") || !strings.Contains(h, "["+z+"]") {
		t.Error("page lacks places left, the time of counting or the class code")
	}
	for _, private := range []string{"Asha", "R1", "mitti@okbank", "150.50"} {
		if strings.Contains(h, private) {
			t.Errorf("the public page contains %q", private)
		}
	}
	// A place someone on the waitlist is ahead for is not advertised.
	g.book(a, "Ben", 2, "waitlist")
	if strings.Contains(g.page(), "1 of 4 places left") || !strings.Contains(g.page(), "Full: join the waitlist") {
		t.Error("the page offers a place the waitlist has first call on")
	}
	g.ok(PageSaved{})
	g.now = clock.AddDate(0, 0, 5) // class a has begun: its saved card hides itself
	if stale() {
		t.Error("a class that simply started made the page stale")
	}
	g.ok(CancelRun{z}, "cancel-class")
	if !stale() {
		t.Error("a cancelled class is still on the saved page and nothing says so")
	}
}

func TestPageEscapesWhatWasTyped(t *testing.T) {
	g := setup(t)
	f := form(t, pottery)
	f.ID, f.Title, f.About = "W-1", `Pots "><script>alert(1)</script>`, "</style><img src=x>"
	g.ok(f)
	g.class(4, on("2027-01-09")...)
	if h := g.page(); strings.Contains(h, "<script>alert") || strings.Contains(h, "<img") || strings.Count(h, "<script>") != 1 {
		t.Error("typed text reached the page as markup")
	}
}

func TestRequestComesBackWhole(t *testing.T) {
	g := setup(t)
	c := g.class(4, on("2027-01-09")...)
	q, err := g.b.ReadRequest("Booking request\r\nClass: Pots [C-9] [" + c + "]\nName: Asha Rao\nPhone: +44 7700 900123\nPlaces: 2\nNote: I am left-handed: is that fine?")
	if err != nil || q != (Request{c, "Asha Rao", "+44 7700 900123", 2, "I am left-handed: is that fine?", ""}) {
		t.Errorf("%+v %v", q, err)
	}
	for _, bad := range []string{"", "Hi, two places on Saturday?", "Class: Pots [C-1]\nName: Asha", "Class: Pots [C-7]\nName: Asha\nPlaces: 1"} {
		if _, err := g.b.ReadRequest(bad); err == nil {
			t.Errorf("%q was read as a request", bad)
		}
	}
}

// Review: a guest who read a copy of the page saved before the class moved asks
// for the old date. The request still names the class, so it used to be read
// without a word, and the maker took a deposit for a date the guest never chose.
func TestRequestFromAnOldPageSaysSo(t *testing.T) {
	g := setup(t)
	c := g.class(4, on("2027-01-09")...)
	req := "Booking request\nClass: Wheel pottery [" + c + "]\nStarts: Sat 9 Jan 2027, 10:00 to 13:00\nName: Asha\nPlaces: 1"
	if q, err := g.b.ReadRequest(req); err != nil || q.Warning != "" {
		t.Fatalf("a request for the current date warned: %+v %v", q, err)
	}
	g.ok(ChangeRun{ID: c, Sessions: on("2027-01-16"), Venue: "Studio", Cap: 4, Listed: true})
	q, err := g.b.ReadRequest(req)
	if err != nil || !strings.Contains(q.Warning, "Sat 9 Jan 2027") || !strings.Contains(q.Warning, "now starts Sat 16 Jan 2027") {
		t.Errorf("a request for the old date read as current: %+v %v", q, err)
	}
}

// Review (trap 20): the same guest typed twice without a phone number became two
// bookings and held twice the places, with no question asked.
func TestSameGuestTypedTwiceIsAsked(t *testing.T) {
	g := setup(t)
	c := g.class(8, on("2027-01-09")...)
	g.book(c, "Asha Rao", 2)
	g.asks("duplicate", AddBooking{RunID: c, Name: "asha  rao.", Places: 2})
	g.book(c, "asha  rao.", 2, "duplicate")
	g.book(c, "Ben", 1)
	if n := g.b.taken(c); n != 5 {
		t.Errorf("taken %d, want 5", n)
	}
}

// Review: with your own price below cost, break-even sits above the planned
// group, and the planned group dropped out of the "what the class makes" table.
func TestPlannedGroupIsAlwaysShown(t *testing.T) {
	f := form(t, pottery)
	f.OwnPrice, f.Planned = "700", 3 // each guest adds 700 - 150.50 = 549.50; 3300 / 549.50 -> 7
	p, err := f.Quote(India)
	if err != nil {
		t.Fatal(err)
	}
	var got []int
	for _, o := range p.Outcomes {
		got = append(got, o.People)
		if o.People == 3 && o.Result != 3*54950-330000 {
			t.Errorf("3 guests: %d", o.Result)
		}
	}
	if fmt.Sprint(got) != "[1 3 6 7 8]" {
		t.Errorf("outcomes for %v, want [1 3 6 7 8]", got)
	}
}

// ---------- links, numbers, words ----------

func TestPhoneNumbers(t *testing.T) {
	cases := []struct {
		in   string
		m    Market
		want string
	}{
		{"98765 43210", India, "919876543210"}, {"098765-43210", India, "919876543210"}, {"+91 98765 43210", India, "919876543210"},
		{"919876543210", India, "919876543210"}, {"0917 123 4567", Philippines, "639171234567"}, {"+63 0917 123 4567", Philippines, "639171234567"},
		{"+44 7700 900123", India, "447700900123"}, {"0044 7700 900123", India, "447700900123"}, {"", India, ""},
	}
	for _, c := range cases {
		if got, err := parsePhone(c.in, c.m); err != nil || got != c.want {
			t.Errorf("%q gives %q, %v", c.in, got, err)
		}
	}
	// A foreign or short number without its country code must not become a stranger's.
	for _, bad := range []string{"7700 900", "12345 67890", "447700900123", "+0123456789"} {
		if got, err := parsePhone(bad, India); err == nil {
			t.Errorf("%q was read as %q", bad, got)
		}
	}
}

func TestPaymentRequests(t *testing.T) {
	g := setup(t)
	k := g.book(g.class(8, on("2027-01-09")...), "Asha", 2)
	bk, due, err := g.b.AmountDue(k)
	if err != nil {
		t.Fatal(err)
	}
	link, err := g.b.UPILink(bk, due)
	if want := "upi://pay?pa=mitti@okbank&pn=Mitti%20Studio&am=800.00&cu=INR&tn=Booking%20B-1"; err != nil || link != want {
		t.Errorf("link %q, want %q (%v)", link, want, err)
	}
	g.pay(k, "800", "R1")
	if _, due, _ := g.b.AmountDue(k); due != 122000 {
		t.Errorf("after the deposit the balance due is %d", due)
	}

	ph := &rig{t, New(), clock}
	ph.ok(SaveSettings{Studio: "Luad", Market: Philippines, WhatsApp: "0917 123 4567", GCash: "09171234567", HoldDays: 2})
	ph.ok(form(t, pottery))
	k = ph.book(ph.class(8, on("2027-01-09")...), "Bea", 1)
	if txt := ph.see(k).Messages[0].Text; !strings.Contains(txt, "Send ₱400 by GCash to 0917 123 4567") {
		t.Errorf("GCash request reads %q", txt)
	}
	ph.refused("country cannot change", SaveSettings{Studio: "Luad", Market: India, HoldDays: 2})
	ph.refused("does not look like a UPI ID", SaveSettings{Studio: "Luad", Market: Philippines, UPI: "09171234567", HoldDays: 2})
}

func TestWaitlistMessageAsksForNoMoney(t *testing.T) {
	g := setup(t)
	c := g.class(1, on("2027-01-09")...)
	g.book(c, "Asha", 1)
	m := g.see(g.book(c, "Ben", 1, "waitlist")).Messages
	if len(m) != 1 || !strings.Contains(m[0].Text, "do not pay") || strings.Contains(m[0].Text, "UPI") {
		t.Errorf("%+v", m)
	}
}

func TestMoneyText(t *testing.T) {
	if got := India.Format(12345678900); got != "₹12,34,56,789" {
		t.Error(got)
	}
	if got := Philippines.Format(-123456750); got != "-₱1,234,567.50" {
		t.Error(got)
	}
	for _, bad := range []string{"", "-5", "1.234", "1e5", "12a", ".", "5."} {
		if _, err := parseMoney("x", bad, false); err == nil {
			t.Errorf("%q was read as money", bad)
		}
	}
	if n, err := parseMoney("x", "1,20,000.5", false); err != nil || n != 12000050 {
		t.Error(n, err)
	}
}
