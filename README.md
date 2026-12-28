# Craft Workshop & Experience Booking Page

A booking book for craft studios that run paid hands-on classes. It prices each place from the materials a guest uses, publishes dated classes (one or several sessions) with a limit on places and a skill level, asks for a deposit by UPI or GCash, and keeps the roster, moves and waitlist for every class. It also writes a one-file booking page that guests use to send you a request on WhatsApp.

It is part of **Open MSME**, free open-source tools for micro and small businesses in India and the Philippines: <https://sreenivas-sadhu-prabhakara.github.io/openmsme/>.

One Go binary, standard library only. It serves its interface on `127.0.0.1`, keeps everything in one JSON file on the same computer, and makes no outbound network connection.

## What it does

- **Price per place.** Materials per guest (pack cost × amount used ÷ pack size, rounded up to the next paisa or centavo), plus the whole-class costs shared over the group you plan on, plus profit per guest, plus any tax you type. The result is rounded up to a step you pick (₹/₱ 1, 5, 10, 50 or 100), or you type your own price. The tool shows the break-even group size and what the class makes or loses at 1 guest, at break-even, at the planned group and full. It warns when a class loses money even full, when no costs are listed, and when the deposit does not cover one guest's materials.
- **Classes.** A dated run of a workshop: one or more sessions, a place, a limit on places (up to the workshop's largest group) and whether it is on the booking page. A class copies its price, deposit, materials and class costs when it is published, so a later price change never touches guests already booked.
- **Places.** Every path that takes a place goes through one check: new booking, bigger party, move, offer from the waitlist, undoing a cancellation. An unpaid hold keeps its place until you release it; a passed deadline is flagged, never acted on by itself. Overlapping classes, and a second booking in one class with the same name or phone number, need your yes.
- **Deposits and payments.** The tool writes the deposit request with a `upi://pay` link and QR code (India) or your GCash number (Philippines). A payment counts only when you record it, tick that you have seen the money yourself, and (for UPI or GCash) type its reference number. A reference already recorded is flagged. Payments are append-only: a mistake is reversed by a new entry that names the one it cancels. Every balance is replayed from the payment list.
- **Roster, moves, waitlist.** Status per booking (awaiting deposit, part paid, booked, came, did not come, waitlist, cancelled) is worked out, not stored. The waitlist is first come, first served among parties that fit; letting someone jump ahead needs your yes. Changing a class's dates or place marks each guest as not yet agreed. A cancelled class or booking leaves its money on the to-do list until you refund it or record that you keep it. Printable roster.
- **Messages.** Prepared texts with `wa.me` and `sms:` links you tap on your own device. "Sent" is recorded only when you mark it.
- **Booking page.** A self-contained HTML file with a strict CSP, no guest data and no server calls. It hides classes that have started, does not advertise places already promised to the waitlist, and tells guests not to pay before you confirm. The tool tells you when the saved copy is out of date. A guest's request is pasted back into the tool, which fills in a form for you to check; it books nothing by itself.

## Who it's for

Artisans and studios running paid experiences (pottery, block-print, weaving, bamboo, jewellery) for tourists and hobbyists, who today take bookings over chat. For pricing your own making time, see the sibling [Living-Wage Craft Pricing Calculator](https://sreenivas-sadhu-prabhakara.github.io/living-wage-craft-pricing-calculator/); for deposits on commissioned pieces, the [Deposit-Protected Commission Manager](https://sreenivas-sadhu-prabhakara.github.io/deposit-protected-commission-manager/).

## The named rules and formats it implements

No statute governs this tool's arithmetic. These are the external formats it emits:

| What | How the tool uses it | Source | Checked |
|---|---|---|---|
| UPI deep link `upi://pay` with `pa` (payee address), `pn` (payee name), `am` (amount), `cu` (currency, INR), `tn` (note) | Deposit and balance requests; amount in rupees with two decimals, from integer paise | NPCI UPI Linking Specification, as documented at <https://developers.google.com/pay/india/api/android/in-app-payments> (which also says a "success" status must be checked with your PSP before trusting it) | 28 Dec 2026 |
| WhatsApp click-to-chat `https://wa.me/<number>?text=<urlencoded>`, number in international format without `+`, zeroes, brackets or dashes | Every prepared message; the booking page's request | <https://faq.whatsapp.com/5913398998672934> | 22 Dec 2026 |
| QR code, Model 2, error correction level M, byte mode | The UPI link as a scannable image, drawn by the tool's own encoder in `internal/qr` | ISO/IEC 18004 (encoder tested against known Reed–Solomon, format and version bit vectors; the earlier build decoded a generated code back to its link) | 22 Dec 2026 |
| GCash | Your 11-digit Philippine mobile number shown in the message. No GCash link or QR is generated. | none needed | — |

Tax (GST in India, VAT in the Philippines) is a figure **you type** as a percentage inside the price. The tool does not know whether you must register or charge it, or at what rate. Check the current rules.

## Install and run

Go 1.25 or newer.

```sh
go build
./craft-workshop-experience-booking-page -addr 127.0.0.1:8080 -data ./craft-workshop-experience-booking-page-data.json
```

Open `http://127.0.0.1:8080`. Tests: `go vet ./... && go test ./...`.

The data file holds guests' names, phone numbers and payments. It is written with owner-only permissions (0600); anyone who can log in as you, or an administrator of the computer, can read it, and so can anyone you give a copy to. Back it up by copying it. Run one copy of the tool per data file: a second copy is detected and refused before it overwrites anything. A damaged or cut-off data file is refused at start, never treated as an empty book.

## Scope and accuracy: what it does not do

- It takes no money and sends no message. It cannot see your UPI or GCash account, so a deposit is "in" only when you say you saw it.
- It does not sync between devices. One computer, one data file.
- The booking page is a static copy. Places left are as of the moment you saved it; a request from it is a request, not a booking.
- Clash checking assumes one teacher and one room, and knows nothing about travel, setup or firing time between classes.
- Phone numbers typed without `+` are read as local to your country; a foreign visitor's number must start with `+` and their country code.
- It is not an accounting, tax or invoicing system and issues no receipts or tax invoices. It does not advise on refund law, consumer rights, permits or insurance for running classes.
- "Makes or loses" counts materials and the class costs you listed, and tax inside the price. It does not count anything you did not list.

MIT licensed.
