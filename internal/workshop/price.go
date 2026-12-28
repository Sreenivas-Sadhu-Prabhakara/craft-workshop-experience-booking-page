package workshop

import (
	"fmt"
	"slices"
)

// KitItem is one material or tool each guest uses up. The pack size and the
// amount per person are in the same unit, held in thousandths, so "10 kg" is
// 10000 and "1.5 kg" is 1500.
type KitItem struct {
	Name      string `json:"name"`
	Unit      string `json:"unit"`
	PackCost  int64  `json:"packCostMinor"`
	PackSize  int64  `json:"packSizeMilli"`
	PerPerson int64  `json:"perPersonMilli"`
}

// Cost is what one guest's share of the pack costs, rounded up.
func (k KitItem) Cost() int64 { return ceilDiv(k.PackCost*k.PerPerson, k.PackSize) }

// FixedCost is paid once for the whole class however few people come.
type FixedCost struct {
	Name string `json:"name"`
	Cost int64  `json:"costMinor"`
}

// Outcome is what a class makes or loses with a given number of guests.
type Outcome struct {
	People int   `json:"people"`
	Result int64 `json:"resultMinor"`
}

// Pricing shows every step from materials to the price on the page.
type Pricing struct {
	KitLines   []int64   `json:"kitLinesMinor"`
	Kit        int64     `json:"kitMinor"`
	Fixed      int64     `json:"fixedMinor"`
	FixedShare int64     `json:"fixedShareMinor"`
	Profit     int64     `json:"profitMinor"`
	BeforeTax  int64     `json:"beforeTaxMinor"`
	Calculated int64     `json:"calculatedMinor"`
	Price      int64     `json:"priceMinor"`
	Tax        int64     `json:"taxMinor"`
	Net        int64     `json:"netMinor"`
	BreakEven  int       `json:"breakEven"` // 0 means no number of guests covers the costs
	Outcomes   []Outcome `json:"outcomes"`
	Warnings   []string  `json:"warnings"`
}

// Terms are the figures a class was published with. They are copied onto the
// class, so changing a workshop later never changes a class people have booked.
type Terms struct {
	Level   string `json:"level"`
	Price   int64  `json:"priceMinor"`
	Deposit int64  `json:"depositMinor"`
	Kit     int64  `json:"kitMinor"`
	Fixed   int64  `json:"fixedMinor"`
	TaxBps  int64  `json:"taxBps"`
}

// taxInside is the tax contained in a tax-inclusive amount, rounded up.
func taxInside(gross, bps int64) int64 { return ceilDiv(gross*bps, 10000+bps) }

// perGuest is what one more guest adds towards the fixed costs.
func (t Terms) perGuest() int64 { return t.Price - taxInside(t.Price, t.TaxBps) - t.Kit }

// result is what the class makes with n guests all paying the full price.
func (t Terms) result(n int) int64 { return int64(n)*t.perGuest() - t.Fixed }

// breakEven is the fewest guests that cover the costs, or 0 if none do.
func (t Terms) breakEven() int {
	each := t.perGuest()
	switch {
	case each < 0 || (each == 0 && t.Fixed > 0):
		return 0
	case t.Fixed == 0:
		return 1
	}
	return int(ceilDiv(t.Fixed, each))
}

func (w Workshop) terms(m Market) Terms {
	p := w.price(m)
	return Terms{Level: w.Level, Price: p.Price, Deposit: w.Deposit, Kit: p.Kit, Fixed: p.Fixed, TaxBps: w.TaxBps}
}

// price works out one guest's price:
//
//	materials per guest + (whole-class costs / planned group) + profit per guest
//	+ tax, then rounded up to the step the maker chose.
func (w Workshop) price(m Market) Pricing {
	p := Pricing{KitLines: []int64{}, Profit: w.Profit, Warnings: []string{}}
	for _, k := range w.Kit {
		p.KitLines = append(p.KitLines, k.Cost())
		p.Kit += k.Cost()
	}
	for _, f := range w.Fixed {
		p.Fixed += f.Cost
	}
	p.FixedShare = ceilDiv(p.Fixed, int64(w.Planned))
	p.BeforeTax = p.Kit + p.FixedShare + p.Profit
	p.Calculated = ceilDiv(p.BeforeTax*(10000+w.TaxBps), 10000)
	p.Calculated = ceilDiv(p.Calculated, w.RoundTo) * w.RoundTo
	p.Price = p.Calculated
	if w.OwnPrice > 0 {
		p.Price = w.OwnPrice
	}
	p.Tax = taxInside(p.Price, w.TaxBps)
	p.Net = p.Price - p.Tax

	t := Terms{Price: p.Price, Kit: p.Kit, Fixed: p.Fixed, TaxBps: w.TaxBps}
	p.BreakEven = t.breakEven()
	sizes := []int{1, p.BreakEven - 1, p.BreakEven, w.Planned, w.Cap}
	slices.Sort(sizes) // the planned group may sit below break-even and must still show
	for _, n := range slices.Compact(sizes) {
		if n >= 1 && n <= w.Cap {
			p.Outcomes = append(p.Outcomes, Outcome{n, t.result(n)})
		}
	}

	warn := func(f string, a ...any) { p.Warnings = append(p.Warnings, fmt.Sprintf(f, a...)) }
	switch {
	case p.Price == 0:
		warn("The price is nought. Add your materials and costs, or type a price.")
	case p.BreakEven == 0:
		warn("Every guest costs more than they pay. This class loses money however many come.")
	case p.BreakEven > w.Cap:
		warn("It takes %d guests to cover the costs, and the class holds %d. It loses money even when full.", p.BreakEven, w.Cap)
	case p.BreakEven > w.Planned:
		warn("With the %d guests you plan on, this class loses %s. It takes %d to cover the costs.", w.Planned, m.Format(-t.result(w.Planned)), p.BreakEven)
	}
	if len(w.Kit) == 0 {
		warn("No materials are listed, so the price assumes each guest uses nothing.")
	}
	if len(w.Fixed) == 0 {
		warn("No whole-class costs are listed. Your own teaching time, the room, a helper and the firing are not in this price.")
	}
	if w.Deposit > p.Price {
		warn("The deposit is more than the price.")
	} else if w.Deposit < p.Kit {
		warn("The deposit (%s) is less than one guest's materials (%s). A guest who does not come leaves you out of pocket.", m.Format(w.Deposit), m.Format(p.Kit))
	}
	return p
}
