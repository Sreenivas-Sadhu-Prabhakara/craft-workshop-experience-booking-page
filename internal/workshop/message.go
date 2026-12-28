package workshop

import (
	"errors"
	"fmt"
	"net/url"
	"strings"
)

// THIS TOOL SENDS NOTHING AND TAKES NO MONEY. It writes the words and builds a
// link that opens WhatsApp or the phone's own messages on the maker's device,
// where the maker presses send. A deposit goes from the guest's app straight to
// the maker's account, which this tool cannot see.

// Message is a prepared text with links that open it, ready to send.
type Message struct {
	Label    string `json:"label"`
	Text     string `json:"text"`
	WhatsApp string `json:"whatsapp"` // empty when there is no phone number
	SMS      string `json:"sms"`
	QR       bool   `json:"qr"` // a UPI code goes with it
}

func escape(s string) string { return strings.ReplaceAll(url.QueryEscape(s), "+", "%20") }

// UPILink builds the upi://pay link for a booking: pa, pn, am, cu and tn, per
// NPCI's UPI Linking Specifications. The address is left unescaped, as in the
// specification's own examples.
func (b *Book) UPILink(k Booking, amount int64) (string, error) {
	s := b.Settings
	if s.Market != India || s.UPI == "" {
		return "", errors.New("add your UPI ID in Settings first")
	}
	if amount <= 0 {
		return "", errors.New("nothing is due on this booking")
	}
	return "upi://pay?pa=" + s.UPI + "&pn=" + escape(s.Studio) + "&am=" + decimal(amount) + "&cu=INR&tn=" + escape("Booking "+k.ID), nil
}

// AmountDue is what a request asks for now: the deposit until it is in, then
// the balance.
func (b *Book) AmountDue(id string) (Booking, int64, error) {
	k, r, err := b.open(id)
	if err != nil {
		return Booking{}, 0, err
	}
	if k.State != stateActive || r.Cancelled {
		return Booking{}, 0, errors.New("this booking holds no place, so nothing is due")
	}
	if short := k.depositDue() - b.paid(k.ID); short > 0 {
		return *k, short, nil
	}
	return *k, max(0, k.total()-b.paid(k.ID)), nil
}

func (b *Book) howToPay(k Booking, amount int64) string {
	s := b.Settings
	switch {
	case s.Market == India && s.UPI != "":
		return fmt.Sprintf("Pay %s by UPI to %s (%s). Write %s in the note.", s.Market.Format(amount), s.UPI, s.Studio, k.ID)
	case s.Market == Philippines && s.GCash != "":
		g := "0" + s.GCash[2:]
		return fmt.Sprintf("Send %s by GCash to %s %s %s (%s). Write %s in the message.", s.Market.Format(amount), g[:4], g[4:7], g[7:], s.Studio, k.ID)
	}
	return fmt.Sprintf("Amount to pay: %s. I will send you the payment details.", s.Market.Format(amount))
}

// messages prepares only the texts that are true for this booking right now.
func (b *Book) messages(v BookingView, r *Run, e Env) []Message {
	m, out := b.Settings.Market, []Message{}
	var dates []string
	for _, s := range r.Sessions {
		dates = append(dates, s.String())
	}
	class := fmt.Sprintf("%s\n%s\n%s", b.title(r), strings.Join(dates, "\n"), r.Venue)
	add := func(label, body string, qr bool) {
		msg := Message{Label: label, QR: qr && m == India && b.Settings.UPI != "", Text: "Hello " + v.Name + ",\n" + body}
		if b.Settings.Studio != "" {
			msg.Text += "\n\n" + b.Settings.Studio
		}
		if v.Phone != "" {
			msg.WhatsApp = "https://wa.me/" + v.Phone + "?text=" + escape(msg.Text)
			msg.SMS = "sms:+" + v.Phone + "?&body=" + escape(msg.Text)
		}
		out = append(out, msg)
	}
	places := fmt.Sprintf("%d places", v.Places)
	if v.Places == 1 {
		places = "1 place"
	}
	policy := ""
	if b.Settings.Policy != "" {
		policy = "\n\n" + b.Settings.Policy
	}
	paid := "You have paid nothing yet."
	if v.Paid > 0 {
		paid = fmt.Sprintf("You have paid %s.", m.Format(v.Paid))
	}
	over := r.finished(e.moment())
	switch {
	case r.Cancelled && v.State != stateCancelled:
		body := "I am sorry, this class is cancelled:\n" + class
		if v.Paid > 0 {
			body += fmt.Sprintf("\n\nYou have paid %s. Would you like to move to another date, or have the money back?", m.Format(v.Paid))
		}
		add("Class cancelled", body, false)
	case v.State == stateCancelled:
		body := "Your booking is cancelled:\n" + class
		if v.Reason == noDeposit {
			body = "Your places are released because the deposit did not reach us in time:\n" + class + "\n\nIf you have paid, please send me the reference number."
		}
		add("Booking cancelled", body, false)
	case over:
	case v.State == stateWaitlist:
		add("On the waitlist", fmt.Sprintf("You are on the waitlist for %s:\n%s\n\nThis is not a booking yet. Please do not pay anything. I will write to you if a place opens.", places, class), false)
	default:
		if v.NeedsReply {
			add("Date or place changed", "This class has changed. The details are now:\n"+class+"\n\nDoes this suit you? "+paid+" If it does not, tell me and we will find another date or talk about your payment.", false)
		}
		if v.DepositShort > 0 {
			body := fmt.Sprintf("I am holding %s for you:\n%s\n\nPrice: %s (%s each)\nDeposit due: %s by %s\n%s\n\nYour places are booked once I see the deposit in my account.%s",
				places, class, m.Format(v.Total), m.Format(v.Price), m.Format(v.DepositShort), v.HoldUntil, b.howToPay(v.Booking, v.DepositShort), policy)
			add("Ask for the deposit", body, true)
			break
		}
		body := fmt.Sprintf("You are booked for %s:\n%s\n\nPrice: %s. %s", places, class, m.Format(v.Total), paid)
		if v.Balance > 0 {
			body += fmt.Sprintf(" Balance to pay: %s.", m.Format(v.Balance))
		}
		add("Booking confirmed", body+policy, false)
		if v.Balance > 0 {
			add("Reminder with the balance", fmt.Sprintf("A reminder of your class, %s:\n%s\n\nBalance to pay: %s\n%s", places, class, m.Format(v.Balance), b.howToPay(v.Booking, v.Balance)), true)
		}
	}
	return out
}
