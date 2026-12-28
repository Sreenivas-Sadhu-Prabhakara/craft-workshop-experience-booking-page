package workshop

import (
	"fmt"
	"slices"
	"strings"
)

// Booking statuses shown on screen, all worked out from the record.
const (
	StWaitlist  = "waitlist"
	StAwaiting  = "awaiting deposit"
	StPart      = "part of deposit paid"
	StBooked    = "booked"
	StCame      = "came"
	StNoShow    = "did not come"
	StCancelled = "cancelled"
)

// View is the whole book as the interface shows it.
type View struct {
	Today     string         `json:"today"`
	Settings  Settings       `json:"settings"`
	Levels    []string       `json:"levels"`
	Workshops []WorkshopView `json:"workshops"`
	Runs      []RunView      `json:"classes"`
	Todo      []Todo         `json:"todo"`
	Page      PageView       `json:"page"`
}

// WorkshopView is a workshop with its price worked out.
type WorkshopView struct {
	Workshop
	Pricing Pricing `json:"pricing"`
}

// RunView is a class with its places, money and guests.
type RunView struct {
	Run
	Title     string   `json:"title"`
	Dates     []string `json:"dates"`
	Started   bool     `json:"started"`
	Finished  bool     `json:"finished"`
	Taken     int      `json:"taken"`
	Free      int      `json:"free"`
	Booked    int      `json:"booked"` // places whose deposit is fully in
	Waiting   int      `json:"waiting"`
	BreakEven int      `json:"breakEven"`
	// ResultBooked counts only guests whose deposit is in; ResultHeld counts
	// everyone holding a place. They are kept apart because the second is a hope.
	ResultBooked int64         `json:"resultBookedMinor"`
	ResultHeld   int64         `json:"resultHeldMinor"`
	Received     int64         `json:"receivedMinor"`
	ToCollect    int64         `json:"toCollectMinor"`
	Clashes      []string      `json:"clashes"`
	PriceNow     int64         `json:"priceNowMinor"`
	KitNow       int64         `json:"kitNowMinor"`
	FixedNow     int64         `json:"fixedNowMinor"`
	Bookings     []BookingView `json:"bookings"`
}

// BookingView is one party with its money and what can be sent to them.
type BookingView struct {
	Booking
	Status       string    `json:"status"`
	Total        int64     `json:"totalMinor"`
	Paid         int64     `json:"paidMinor"`
	Balance      int64     `json:"balanceMinor"`
	DepositDue   int64     `json:"depositDueMinor"`
	DepositShort int64     `json:"depositShortMinor"`
	Overdue      bool      `json:"overdue"`
	ToSettle     int64     `json:"toSettleMinor"`
	CanOffer     bool      `json:"canOffer"`
	Payments     []Payment `json:"payments"`
	Messages     []Message `json:"messages"`
}

// Todo is one thing that will go wrong if nobody does it.
type Todo struct {
	Kind      string `json:"kind"`
	RunID     string `json:"classId"`
	BookingID string `json:"bookingId"`
	Text      string `json:"text"`
}

// PageView says whether the saved booking page still tells guests the truth.
type PageView struct {
	SavedAt string `json:"savedAt"`
	Stale   bool   `json:"stale"`
	Listed  int    `json:"listed"`
	Blocker string `json:"blocker"`
}

func (b *Book) bookingView(k Booking, r *Run, e Env) BookingView {
	v := BookingView{Booking: k, Payments: []Payment{}}
	for _, p := range b.Payments {
		if p.BookingID == k.ID {
			v.Payments = append(v.Payments, p)
		}
	}
	v.Paid = b.paid(k.ID)
	v.Status = b.status(k)
	if k.State == stateActive {
		v.Total, v.DepositDue = k.total(), k.depositDue()
		v.Balance = v.Total - v.Paid
		v.DepositShort = max(0, v.DepositDue-v.Paid)
		waiting := v.DepositShort > 0 && k.Attendance == "" && !r.Cancelled
		v.Overdue = waiting && (e.today() > k.HoldUntil || r.started(e.moment()))
		if r.Cancelled {
			v.Balance, v.DepositShort, v.ToSettle = 0, 0, max(0, v.Paid)
		}
	} else if !k.Kept {
		v.ToSettle = max(0, v.Paid)
	}
	if k.State == stateWaitlist && !r.Cancelled && !r.started(e.moment()) {
		v.CanOffer = k.Places <= r.Cap-b.taken(r.ID)
	}
	v.Messages = b.messages(v, r, e)
	return v
}

func (b *Book) status(k Booking) string {
	paid := b.paid(k.ID)
	switch {
	case k.State == stateWaitlist:
		return StWaitlist
	case k.State == stateCancelled:
		return StCancelled
	case k.Attendance == came:
		return StCame
	case k.Attendance == noShow:
		return StNoShow
	case paid >= k.depositDue():
		return StBooked
	case paid > 0:
		return StPart
	}
	return StAwaiting
}

func (b *Book) runView(r Run, e Env) RunView {
	v := RunView{Run: r, Title: b.title(&r), Bookings: []BookingView{}, BreakEven: r.Terms.breakEven(), Clashes: []string{}}
	for _, s := range r.Sessions {
		v.Dates = append(v.Dates, s.String())
	}
	v.Started, v.Finished = r.started(e.moment()), r.finished(e.moment())
	v.Taken = b.taken(r.ID)
	v.Free = r.Cap - v.Taken
	v.ResultBooked, v.ResultHeld = -r.Terms.Fixed, -r.Terms.Fixed
	for _, k := range b.Bookings {
		if k.RunID != r.ID {
			continue
		}
		kv := b.bookingView(k, &r, e)
		v.Bookings = append(v.Bookings, kv)
		v.Received += kv.Paid
		switch k.State {
		case stateWaitlist:
			v.Waiting += k.Places
		case stateActive:
			pays := kv.Total
			if k.Attendance == noShow {
				pays = kv.Paid // the rest will not be paid; the materials were still prepared
			} else {
				v.ToCollect += max(0, kv.Balance)
			}
			gain := pays - taxInside(max(0, pays), r.Terms.TaxBps) - int64(k.Places)*r.Terms.Kit
			v.ResultHeld += gain
			if kv.Status != StAwaiting && kv.Status != StPart {
				v.Booked += k.Places
				v.ResultBooked += gain
			}
		}
	}
	if !r.Cancelled && !v.Finished {
		v.Clashes = append(v.Clashes, b.clashes(r.ID, r.Sessions)...)
	}
	if w, err := b.workshop(r.WorkshopID); err == nil {
		now := w.price(b.Settings.Market)
		v.PriceNow, v.KitNow, v.FixedNow = now.Price, now.Kit, now.Fixed
	}
	// Working order: people who hold a place, then the waitlist in turn, then
	// the cancelled ones.
	rank := map[string]int{stateActive: 0, stateWaitlist: 1, stateCancelled: 2}
	slices.SortStableFunc(v.Bookings, func(x, y BookingView) int { return rank[x.State] - rank[y.State] })
	return v
}

// Look builds the whole view.
func (b *Book) Look(e Env) View {
	v := View{Today: e.today(), Settings: b.Settings, Levels: Levels, Workshops: []WorkshopView{}, Runs: []RunView{}, Todo: []Todo{}}
	for _, w := range b.Workshops {
		v.Workshops = append(v.Workshops, WorkshopView{w, w.price(b.Settings.Market)})
	}
	for _, r := range b.Runs {
		v.Runs = append(v.Runs, b.runView(r, e))
	}
	slices.SortStableFunc(v.Runs, func(x, y RunView) int {
		return strings.Compare(x.Sessions[0].begins(), y.Sessions[0].begins())
	})
	v.Page = b.pageView(e)
	v.Todo = b.todo(v, e)
	return v
}

func (b *Book) todo(v View, e Env) []Todo {
	out := []Todo{}
	m := b.Settings.Market
	soon := e.Now.AddDate(0, 0, 7).Format(dateForm)
	for _, r := range v.Runs {
		where := fmt.Sprintf("%s %s", r.ID, r.Title)
		add := func(kind, id, f string, a ...any) {
			out = append(out, Todo{kind, r.ID, id, fmt.Sprintf(f, a...)})
		}
		for _, k := range r.Bookings {
			switch {
			case r.Cancelled && k.State == stateActive:
				refund := ""
				if k.Paid > 0 {
					refund = " and refund " + m.Format(k.Paid)
				}
				add("move", k.ID, "%s: the class is cancelled. Move %s to another class, or cancel the booking%s.", where, k.Name, refund)
			case k.State == stateWaitlist && r.Cancelled:
				add("move", k.ID, "%s: the class is cancelled. Tell %s, who was on the waitlist.", where, k.Name)
			case k.ToSettle > 0:
				add("money", k.ID, "%s: %s holds no place, and you still have their %s. Refund it, or record that you are keeping it.", where, k.Name, m.Format(k.ToSettle))
			case k.State == stateActive && k.Balance < 0:
				add("money", k.ID, "%s: %s has paid %s too much.", where, k.Name, m.Format(-k.Balance))
			}
			if k.Overdue {
				add("deposit", k.ID, "%s: no full deposit from %s, due %s. %d places are blocked. Remind them, extend, or release the places.", where, k.Name, k.HoldUntil, k.Places)
			}
			if k.NeedsReply && !r.Cancelled && !r.Finished {
				add("reply", k.ID, "%s: %s has not agreed to the changed date or place.", where, k.Name)
			}
		}
		if i := slices.IndexFunc(r.Bookings, func(k BookingView) bool { return k.CanOffer }); i >= 0 {
			k := r.Bookings[i]
			add("offer", k.ID, "%s: %d places are free and %s (%d) is next on the waitlist.", where, r.Free, k.Name, k.Places)
		}
		if !r.Cancelled && !r.Started && r.Sessions[0].Date <= soon && r.ResultBooked < 0 {
			need := "No number of guests covers the costs at this price."
			if r.BreakEven > 0 {
				need = fmt.Sprintf("It takes %d to cover the costs.", r.BreakEven)
			}
			add("loss", "", "%s starts %s with %d booked places. With only those it loses %s. %s", where, r.Dates[0], r.Booked, m.Format(-r.ResultBooked), need)
		}
	}
	if v.Page.Stale {
		out = append(out, Todo{"page", "", "", "Your booking page has changed since you last saved it, so guests may see old dates or places. Save it again and replace the old copy."})
	}
	return out
}
