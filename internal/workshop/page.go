package workshop

import (
	"crypto/sha256"
	_ "embed"
	"encoding/base64"
	"errors"
	"fmt"
	"html/template"
	"io"
	"regexp"
	"strconv"
	"strings"
)

// The booking page is one self-contained HTML file. The maker puts it on any
// web host. It carries no guest's name or number, asks nothing of any server,
// and turns the form into a WhatsApp message the guest sends.

//go:embed page.html
var pageHTML string

//go:embed page.css
var pageCSS string

//go:embed page.js
var pageJS string

var pageTemplate = template.Must(template.New("page").Parse(pageHTML))

type pageClass struct {
	ID, Title, Craft, Level, About, Includes, Venue string
	Starts                                          string
	Dates                                           []string
	Price, Deposit, Left                            string
	Full                                            bool
	Most                                            int
}

type pageData struct {
	Studio, Phone, Policy, AsOf, Lang string
	CSS                               template.CSS
	JS                                template.JS
	CSSHash, JSHash                   string
	Classes                           []pageClass
}

func hashOf(s string) string {
	h := sha256.Sum256([]byte(s))
	return "sha256-" + base64.StdEncoding.EncodeToString(h[:])
}

func (b *Book) pageData(e Env) pageData {
	s := b.Settings
	d := pageData{Studio: s.Studio, Phone: s.WhatsApp, Policy: s.Policy, AsOf: e.Now.Format("2 Jan 2006, 15:04"), Lang: "en-" + string(s.Market),
		CSS: template.CSS(pageCSS), JS: template.JS(pageJS), CSSHash: hashOf(pageCSS), JSHash: hashOf(pageJS)}
	for _, r := range b.pageRuns(e) {
		w, err := b.workshop(r.WorkshopID)
		if err != nil {
			continue
		}
		c := pageClass{ID: r.ID, Title: w.Title, Craft: w.Craft, Level: r.Terms.Level, About: w.About, Includes: w.Includes, Venue: r.Venue,
			Starts: r.Sessions[0].begins(), Price: s.Market.Format(r.Terms.Price), Most: r.Cap}
		if r.Terms.Deposit > 0 {
			c.Deposit = s.Market.Format(r.Terms.Deposit)
		}
		for _, x := range r.Sessions {
			c.Dates = append(c.Dates, x.String())
		}
		// Places promised to people already on the waitlist are not advertised.
		left := r.Cap - b.taken(r.ID)
		for _, q := range b.queue(r.ID) {
			left -= q.Places
		}
		c.Full = left <= 0
		c.Left = fmt.Sprintf("%d of %d places left", left, r.Cap)
		d.Classes = append(d.Classes, c)
	}
	return d
}

// pageRuns is the classes that belong on the page: listed, live and not started.
func (b *Book) pageRuns(e Env) []Run {
	var out []Run
	for _, r := range b.Runs {
		if r.Listed && !r.Cancelled && !r.started(e.moment()) {
			out = append(out, r)
		}
	}
	return out
}

func (b *Book) pageBlocker() string {
	switch {
	case b.Settings.Studio == "":
		return "Add your studio name in Settings first."
	case b.Settings.WhatsApp == "":
		return "Add your WhatsApp number in Settings first. Guests' requests go to it."
	}
	return ""
}

func (b *Book) pageView(e Env) PageView {
	v := PageView{SavedAt: b.Page.SavedAt, Listed: len(b.pageRuns(e)), Blocker: b.pageBlocker()}
	if v.SavedAt == "" {
		return v
	}
	now := b.pageParts(e)
	for id, h := range now {
		if b.Page.Parts[id] != h {
			v.Stale = true
		}
	}
	// A class that has simply started drops off the saved page by itself. One
	// that was cancelled or taken off the page does not.
	for id := range b.Page.Parts {
		if r, err := b.run(id); err == nil && now[id] == "" && !r.started(e.moment()) {
			v.Stale = true
		}
	}
	return v
}

// pageParts is a hash of everything a guest reads about each class, and of the
// studio's own details under "studio".
func (b *Book) pageParts(e Env) map[string]string {
	d := b.pageData(e)
	parts := map[string]string{"studio": hashOf(d.Studio + "\n" + d.Phone + "\n" + d.Policy)}
	for _, c := range d.Classes {
		parts[c.ID] = hashOf(fmt.Sprintf("%+v", c))
	}
	return parts
}

// WritePage renders the booking page.
func (b *Book) WritePage(w io.Writer, e Env) error {
	if why := b.pageBlocker(); why != "" {
		return errors.New(why)
	}
	return pageTemplate.Execute(w, b.pageData(e))
}

// PageSaved records that the maker took a copy of the page.
type PageSaved struct{}

func (PageSaved) Apply(b *Book, e Env) error {
	if why := b.pageBlocker(); why != "" {
		return errors.New(why)
	}
	b.Page = PageRecord{SavedAt: e.moment(), Parts: b.pageParts(e)}
	return nil
}

// ---------- the request that comes back ----------

// Request is what a guest's pasted message said. It only fills in a form for
// the maker to check: it books nothing.
type Request struct {
	RunID  string `json:"classId"`
	Name   string `json:"name"`
	Phone  string `json:"phone"`
	Places int    `json:"places"`
	Note   string `json:"note"`
	// Warning says the guest read an older copy of the page than the class now is.
	Warning string `json:"warning"`
}

var classCode = regexp.MustCompile(`\[(C-[0-9]+)\]`)

// ReadRequest picks the fields out of a pasted request, refusing one that has
// been cut short rather than guessing.
func (b *Book) ReadRequest(msg string) (Request, error) {
	var q Request
	var starts string
	if len(msg) > 5000 {
		return q, errors.New("that message is too long to be a booking request")
	}
	for l := range strings.Lines(msg) {
		label, value, ok := strings.Cut(strings.TrimSpace(l), ":")
		if !ok {
			continue
		}
		value = strings.TrimSpace(value)
		switch strings.ToLower(strings.TrimSpace(label)) {
		case "class":
			// The code is the last bracket; a title may contain its own.
			if m := classCode.FindAllStringSubmatch(value, -1); m != nil {
				q.RunID = m[len(m)-1][1]
			}
		case "name":
			q.Name = value
		case "phone":
			q.Phone = value
		case "places":
			q.Places, _ = strconv.Atoi(value)
		case "note":
			q.Note = value
		case "starts":
			starts = value
		}
	}
	if q.RunID == "" || q.Name == "" || q.Places < 1 {
		return q, errors.New("this does not read as a request from your booking page: it needs a class code such as [C-1], a name and a number of places. Type the booking in by hand")
	}
	r, err := b.run(q.RunID)
	if err != nil {
		return q, err
	}
	if starts != "" && starts != r.Sessions[0].String() {
		q.Warning = fmt.Sprintf("The guest's copy of your page said this class starts %s. It now starts %s. Tell them the new date before you take a deposit.", starts, r.Sessions[0])
	}
	return q, nil
}
