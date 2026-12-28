package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"
)

var clock = time.Date(2027, 1, 4, 10, 0, 0, 0, time.Local)

const (
	settingsOp = `{"studio":"Mitti","market":"IN","whatsapp":"9876543210","upi":"mitti@okbank","gcash":"","policy":"","holdDays":2}`
	workshopOp = `{"title":"Pottery","level":"Beginner","cap":8,"planned":4,"kit":[],"fixed":[],"profit":"1000","roundTo":1,"deposit":"400"}`
	classOp    = `{"workshopId":"W-1","sessions":[{"date":"2027-01-09","start":"10:00","end":"13:00"}],"venue":"Studio","cap":1,"listed":true}`
)

func open(t *testing.T, path string) *Server {
	t.Helper()
	store, err := OpenStore(path)
	if err != nil {
		t.Fatal(err)
	}
	return NewServer(store, fstest.MapFS{"index.html": {Data: []byte("hi")}}, func() time.Time { return clock })
}

func call(s *Server, method, path, body string, header ...string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, "http://127.0.0.1:8080"+path, strings.NewReader(body))
	for i := 0; i+1 < len(header); i += 2 {
		r.Header.Set(header[i], header[i+1])
	}
	w := httptest.NewRecorder()
	s.ServeHTTP(w, r)
	return w
}

func do(t *testing.T, s *Server, name, op string, want int, yes ...string) string {
	t.Helper()
	y, _ := json.Marshal(yes)
	w := call(s, "POST", "/api/do/"+name, fmt.Sprintf(`{"op":%s,"yes":%s}`, op, y))
	if w.Code != want {
		t.Fatalf("%s: status %d, want %d: %s", name, w.Code, want, w.Body)
	}
	return w.Body.String()
}

func ready(t *testing.T) (*Server, string) {
	path := filepath.Join(t.TempDir(), "x-data.json")
	s := open(t, path)
	do(t, s, "settings", settingsOp, 200)
	do(t, s, "workshop", workshopOp, 200)
	do(t, s, "class/add", classOp, 200)
	return s, path
}

func TestLastPlaceGoesToOnePerson(t *testing.T) {
	s, _ := ready(t)
	var mu sync.Mutex
	got := map[int]int{}
	var wg sync.WaitGroup
	for i := range 24 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			w := call(s, "POST", "/api/do/booking/add", fmt.Sprintf(`{"op":{"classId":"C-1","name":"Guest %d","places":1}}`, i))
			mu.Lock()
			got[w.Code]++
			mu.Unlock()
		}()
	}
	wg.Wait()
	if got[200] != 1 || got[409] != 23 {
		t.Errorf("answers %v, want one 200 and 23 questions about the waitlist", got)
	}
}

func TestQuestionThenYes(t *testing.T) {
	s, path := ready(t)
	do(t, s, "booking/add", `{"classId":"C-1","name":"Asha","places":1}`, 200)
	before, _ := os.ReadFile(path)
	body := do(t, s, "booking/add", `{"classId":"C-1","name":"Ben","places":1}`, 409)
	if !strings.Contains(body, `"confirm":"waitlist"`) {
		t.Error(body)
	}
	if after, _ := os.ReadFile(path); !bytes.Equal(before, after) {
		t.Error("a question that was not answered changed the file")
	}
	do(t, s, "booking/add", `{"classId":"C-1","name":"Ben","places":1}`, 200, "waitlist")
}

func TestSurvivesRestart(t *testing.T) {
	s, path := ready(t)
	do(t, s, "booking/add", `{"classId":"C-1","name":"Asha","places":1}`, 200)
	do(t, s, "payment/add", `{"bookingId":"B-1","refund":false,"amount":"400","method":"upi","ref":"R1","date":"2027-01-04","seen":true}`, 200)
	want := call(s, "GET", "/api/state", "").Body.String()
	if got := call(open(t, path), "GET", "/api/state", "").Body.String(); got != want {
		t.Errorf("after a restart:\n%s\nbefore:\n%s", got, want)
	}
	if !strings.Contains(want, `"status":"booked"`) {
		t.Error("the paid booking is not booked")
	}
	if info, _ := os.Stat(path); info.Mode().Perm() != 0o600 {
		t.Errorf("the file is readable by others: %v", info.Mode())
	}
}

func TestSecondCopyCannotOverwrite(t *testing.T) {
	one, path := ready(t)
	two := open(t, path)
	do(t, one, "booking/add", `{"classId":"C-1","name":"Asha","places":1}`, 200)
	body := do(t, two, "booking/add", `{"classId":"C-1","name":"Ben","places":1}`, 500)
	if !strings.Contains(body, "Nothing was saved") {
		t.Error(body)
	}
	raw, _ := os.ReadFile(path)
	if !strings.Contains(string(raw), "Asha") || strings.Contains(string(raw), "Ben") {
		t.Error("the first copy's booking was lost")
	}
	if strings.Contains(call(two, "GET", "/api/state", "").Body.String(), "Ben") {
		t.Error("an unsaved booking shows on screen")
	}
}

func TestDamagedFileIsNotReplaced(t *testing.T) {
	path := filepath.Join(t.TempDir(), "x-data.json")
	// The last two read as JSON but would crash the screen or let a class overbook.
	for _, bad := range []string{`{"version":1,"book`, `{}`, `{"version":2}`, ``,
		`{"version":1,"settings":{"market":"IN"},"classes":[{"id":"C-1","sessions":[],"cap":8}]}`,
		`{"version":1,"settings":{"market":"IN"},"classes":[{"id":"C-1","sessions":[{"date":"2027-01-09","start":"10:00","end":"13:00"}],"cap":8}],"bookings":[{"id":"B-1","classId":"C-1","places":-50,"state":"active"}]}`} {
		if err := os.WriteFile(path, []byte(bad), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := OpenStore(path); err == nil {
			t.Errorf("opened a damaged file %q as an empty book", bad)
		}
	}
}

func TestOtherSitesAreRefused(t *testing.T) {
	s, _ := ready(t)
	if w := call(s, "POST", "/api/do/settings", `{"op":`+settingsOp+`}`, "Origin", "https://evil.example"); w.Code != 403 {
		t.Errorf("another site's request got %d", w.Code)
	}
	r := httptest.NewRequest("GET", "http://evil.example/api/state", nil)
	w := httptest.NewRecorder()
	s.ServeHTTP(w, r)
	if w.Code != http.StatusForbidden {
		t.Errorf("a rebound domain name got %d", w.Code)
	}
}

func TestPageAndQR(t *testing.T) {
	s := open(t, filepath.Join(t.TempDir(), "x-data.json"))
	if w := call(s, "GET", "/api/page", ""); w.Code != 409 || !strings.Contains(w.Body.String(), "studio name") {
		t.Errorf("a page with no studio: %d %s", w.Code, w.Body)
	}
	s, _ = ready(t)
	if w := call(s, "GET", "/api/page", ""); w.Code != 200 || !strings.Contains(w.Body.String(), "wa.me") {
		t.Errorf("page: %d", w.Code)
	}
	if w := call(s, "GET", "/api/qr/B-1", ""); w.Code != 400 {
		t.Errorf("a code for a booking that does not exist: %d", w.Code)
	}
	do(t, s, "booking/add", `{"classId":"C-1","name":"Asha","places":1}`, 200)
	w := call(s, "GET", "/api/qr/B-1", "")
	if _, err := png.Decode(w.Body); w.Code != 200 || err != nil {
		t.Errorf("qr: %d %v", w.Code, err)
	}
}

func TestQuoteSaysWhatIsMissing(t *testing.T) {
	s, _ := ready(t)
	w := call(s, "POST", "/api/quote", `{"cap":8,"planned":0}`)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"incomplete"`) {
		t.Errorf("%d %s", w.Code, w.Body)
	}
	if w := call(s, "POST", "/api/quote", `{"nonsense":1}`); w.Code != 400 {
		t.Errorf("an unknown field got %d", w.Code)
	}
}
