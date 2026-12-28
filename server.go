package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/sreenivas-sadhu-prabhakara/craft-workshop-experience-booking-page/internal/qr"
	"github.com/sreenivas-sadhu-prabhakara/craft-workshop-experience-booking-page/internal/workshop"
)

const maxBodyBytes = 1 << 20

// Server wires the interface and the JSON API over one Store.
type Server struct {
	store *Store
	mux   *http.ServeMux
	now   func() time.Time
}

// NewServer builds the router. now is the clock, passed in so tests can set it.
func NewServer(store *Store, ui fs.FS, now func() time.Time) *Server {
	s := &Server{store: store, mux: http.NewServeMux(), now: now}
	s.mux.Handle("GET /", http.FileServerFS(ui))
	s.mux.HandleFunc("GET /api/state", s.state)
	s.mux.HandleFunc("GET /api/page", s.page)
	s.mux.HandleFunc("GET /api/qr/{booking}", s.qr)
	s.mux.HandleFunc("POST /api/quote", s.quote)
	s.mux.HandleFunc("POST /api/request", s.request)

	change[workshop.SaveSettings](s, "settings")
	change[workshop.SaveWorkshop](s, "workshop")
	change[workshop.ArchiveWorkshop](s, "archive")
	change[workshop.AddRun](s, "class/add")
	change[workshop.ChangeRun](s, "class/change")
	change[workshop.CancelRun](s, "class/cancel")
	change[workshop.AddBooking](s, "booking/add")
	change[workshop.EditBooking](s, "booking/edit")
	change[workshop.OfferPlace](s, "booking/offer")
	change[workshop.MoveBooking](s, "booking/move")
	change[workshop.CancelBooking](s, "booking/cancel")
	change[workshop.RestoreBooking](s, "booking/restore")
	change[workshop.ExtendHold](s, "booking/extend")
	change[workshop.AgreeDates](s, "booking/agree")
	change[workshop.Attend](s, "booking/attend")
	change[workshop.NoteSent](s, "booking/sent")
	change[workshop.AddPayment](s, "payment/add")
	change[workshop.ReversePayment](s, "payment/reverse")
	change[workshop.KeepMoney](s, "payment/keep")
	change[workshop.PageSaved](s, "page/saved")
	return s
}

// change registers POST /api/do/<name>. The body is {"op": {...}, "yes": [...]}
// and the answer is the whole new state.
func change[T workshop.Op](s *Server, name string) {
	s.mux.HandleFunc("POST /api/do/"+name, func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Op  T        `json:"op"`
			Yes []string `json:"yes"`
		}
		if err := decode(w, r, &in); err != nil {
			fail(w, http.StatusBadRequest, err)
			return
		}
		err := s.store.Do(in.Op, workshop.Env{Now: s.now(), Yes: in.Yes})
		var question *workshop.Confirm
		var disk saveError
		switch {
		case errors.As(err, &question):
			reply(w, http.StatusConflict, map[string]string{"confirm": question.Code, "error": question.Message})
		case errors.As(err, &disk):
			fail(w, http.StatusInternalServerError, err)
		case err != nil:
			fail(w, http.StatusBadRequest, err)
		default:
			s.state(w, r)
		}
	})
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	h := w.Header()
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("X-Frame-Options", "DENY")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("Cache-Control", "no-store")
	// Guests' numbers are in here. A web page open in another tab must not be
	// able to read them or make changes, whether by posting to this address or
	// by pointing its own domain name at it.
	host := r.Host
	if name, _, err := net.SplitHostPort(host); err == nil {
		host = name
	}
	if host != "localhost" && net.ParseIP(strings.Trim(host, "[]")) == nil {
		fail(w, http.StatusForbidden, errors.New("open this tool by its own address, such as http://127.0.0.1:8080"))
		return
	}
	if origin := r.Header.Get("Origin"); origin != "" && origin != "http://"+r.Host {
		fail(w, http.StatusForbidden, errors.New("requests from other sites are refused"))
		return
	}
	s.mux.ServeHTTP(w, r)
}

func (s *Server) env() workshop.Env { return workshop.Env{Now: s.now()} }

func (s *Server) state(w http.ResponseWriter, _ *http.Request) {
	out := struct {
		workshop.View
		DataFile string `json:"dataFile"`
	}{DataFile: s.store.Path()}
	s.store.Read(func(b *workshop.Book) { out.View = b.Look(s.env()) })
	reply(w, http.StatusOK, out)
}

// page renders the booking page, to look at or to save.
func (s *Server) page(w http.ResponseWriter, _ *http.Request) {
	var buf bytes.Buffer
	var err error
	s.store.Read(func(b *workshop.Book) { err = b.WritePage(&buf, s.env()) })
	if err != nil {
		fail(w, http.StatusConflict, err)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write(buf.Bytes()) // a broken connection loses nothing: the page can be asked for again
}

// qr draws the UPI code for whatever the booking owes now.
func (s *Server) qr(w http.ResponseWriter, r *http.Request) {
	var link string
	var err error
	s.store.Read(func(b *workshop.Book) {
		var k workshop.Booking
		var due int64
		if k, due, err = b.AmountDue(r.PathValue("booking")); err == nil {
			link, err = b.UPILink(k, due)
		}
	})
	if err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	code, err := qr.Encode(link)
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	img, err := code.PNG(8)
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	w.Header().Set("Content-Type", "image/png")
	_, _ = w.Write(img)
}

func (s *Server) quote(w http.ResponseWriter, r *http.Request) {
	var in workshop.SaveWorkshop
	if err := decode(w, r, &in); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	var market workshop.Market
	s.store.Read(func(b *workshop.Book) { market = b.Settings.Market })
	out, err := in.Quote(market)
	if err != nil {
		// A half-filled form is normal while typing, so this is not an HTTP error.
		reply(w, http.StatusOK, map[string]string{"incomplete": err.Error()})
		return
	}
	reply(w, http.StatusOK, out)
}

func (s *Server) request(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Text string `json:"text"`
	}
	if err := decode(w, r, &in); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	var out workshop.Request
	var err error
	s.store.Read(func(b *workshop.Book) { out, err = b.ReadRequest(in.Text) })
	if err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	reply(w, http.StatusOK, out)
}

func decode(w http.ResponseWriter, r *http.Request, target any) error {
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBodyBytes))
	d.DisallowUnknownFields()
	if err := d.Decode(target); err != nil {
		return fmt.Errorf("could not read what was sent: %w", err)
	}
	return nil
}

func reply(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func fail(w http.ResponseWriter, status int, err error) {
	reply(w, status, map[string]string{"error": err.Error()})
}
