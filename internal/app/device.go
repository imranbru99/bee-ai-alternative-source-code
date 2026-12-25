package app

import (
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/imranbru99/bee-ai-alternative-source-code/internal/platform"
)

// parcel is what a device or program sends.
type parcel struct {
	Text  string `json:"text"`
	Place string `json:"place"`
	At    string `json:"at"`
	Zone  string `json:"zone"`
	ID    string `json:"id"`
}

func signature(secret, ts string, body []byte) string {
	m := hmac.New(sha256.New, []byte(secret))
	m.Write([]byte(ts + "."))
	m.Write(body)
	return hex.EncodeToString(m.Sum(nil))
}

// signedBy checks a header of the form t=…,v1=… that is at most five minutes old.
func signedBy(secret, header string, body []byte, now time.Time) bool {
	var ts, sig string
	for p := range strings.SplitSeq(header, ",") {
		switch k, v, _ := strings.Cut(strings.TrimSpace(p), "="); k {
		case "t":
			ts = v
		case "v1":
			sig = v
		}
	}
	n, err := strconv.ParseInt(ts, 10, 64)
	if err != nil || now.Sub(time.Unix(n, 0)).Abs() > 5*time.Minute {
		return false
	}
	return hmac.Equal([]byte(sig), []byte(signature(secret, ts, body)))
}

// unpack checks the content of a parcel and turns it into a draft.
func (u *self) unpack(p parcel, ref string) (draft, error) {
	d := draft{Text: clean(p.Text, maxText), Place: flat(p.Place, 120), Kind: "device", Zone: u.loc.String(), At: u.now}
	if d.Text == "" {
		return d, platform.UserError("text is missing")
	}
	loc := u.loc
	if p.Zone != "" {
		if !goodZone(p.Zone) {
			return d, platform.UserError("zone is not known")
		}
		d.Zone, loc = p.Zone, zone(p.Zone)
	}
	if p.At != "" {
		t, err := time.Parse(time.RFC3339, p.At)
		if err != nil {
			return d, platform.UserError("at must look like 2026-05-04T18:30:00+02:00")
		}
		if t.After(u.now.Add(10*time.Minute)) || t.Year() < 1900 {
			return d, platform.UserError("at is in the future")
		}
		d.At = t
	}
	d.Day = dayOf(d.At, loc, u.turn())
	if p.ID != "" {
		ref += ":" + p.ID
		d.Ref = platform.Hash(ref)
	}
	return d, nil
}

func (s *service) deviceRoutes() {
	db := s.a.DB
	show := func(u *self, c *ctx, secret Row) error {
		rs, err := db.All("SELECT * FROM devices WHERE user_id=? ORDER BY id DESC", u.uid)
		if err != nil {
			return err
		}
		return s.page(u, c, "devices", Row{"Title": "Devices", "Rows": rs, "Fresh": secret, "Base": s.a.Cfg.BaseURL})
	}
	s.mine("GET /app/devices", func(u *self, c *ctx) error { return show(u, c, nil) })
	s.mine("POST /app/devices", func(u *self, c *ctx) error {
		name := flat(c.F("name"), 60)
		if name == "" {
			return platform.UserError("Name the device.")
		}
		if db.Int("SELECT COUNT(*) FROM devices WHERE user_id=?", u.uid) >= 20 {
			return platform.UserError("You have 20 devices. Remove one first.")
		}
		addr, secret := platform.Token(8), "in_"+platform.Token(20)
		if _, err := db.Insert("devices", Row{"user_id": u.uid, "name": name, "address": addr, "secret": s.a.Seal(secret), "signed": c.F("signed") == "1", "created_at": platform.Now()}); err != nil {
			return err
		}
		return show(u, c, Row{"address": s.a.Cfg.BaseURL + "/in/" + addr, "secret": secret, "signed": c.F("signed") == "1"})
	})
	s.mine("POST /app/devices/{id}/delete", func(u *self, c *ctx) error {
		n, err := db.Changed("DELETE FROM devices WHERE id=? AND user_id=?", c.ID("id"), u.uid)
		if err != nil {
			return err
		}
		if n == 0 {
			return platform.ErrNotFound
		}
		return c.Go("/app/devices", "Removed. Its address no longer works. Entries it sent stay.")
	})
	s.a.Mux.HandleFunc("POST /in/{address}", func(w http.ResponseWriter, r *http.Request) {
		c := &ctx{W: w, R: r, App: s.a}
		code, v := s.receive(c)
		if err := c.JSON(code, v); err != nil {
			return
		}
	})
}

func (s *service) receive(c *ctx) (int, Row) {
	db := s.a.DB
	refuse := func(code int, text string) (int, Row) { return code, Row{"error": text} }
	if !s.a.Allow("in-ip:"+c.IP(), 300, time.Minute) {
		return refuse(429, "too many requests")
	}
	body, err := io.ReadAll(http.MaxBytesReader(c.W, c.R.Body, 64<<10))
	if err != nil {
		return refuse(413, "the limit is 64 KB")
	}
	d, err := db.One("SELECT d.*,u.name AS who,u.timezone FROM devices d JOIN users u ON u.id=d.user_id WHERE d.address=? AND u.status='active'", c.R.PathValue("address"))
	if err != nil {
		return refuse(500, "try again later")
	}
	const no = "unknown address or wrong secret"
	if d == nil {
		return refuse(401, no)
	}
	secret, header := s.a.Open(d.S("secret")), c.R.Header.Get("X-Dogear-Signature")
	bearer, _ := strings.CutPrefix(c.R.Header.Get("Authorization"), "Bearer ")
	switch {
	case secret == "":
		return refuse(401, no)
	case header != "":
		if !signedBy(secret, header, body, time.Now()) {
			return refuse(401, no)
		}
	case d.B("signed"):
		return refuse(401, "this address only takes signed requests")
	case subtle.ConstantTimeCompare([]byte(bearer), []byte(secret)) != 1:
		return refuse(401, no)
	}
	if !s.a.Allow("in:"+d.S("id"), 60, time.Minute) {
		return refuse(429, "the limit is 60 entries a minute")
	}
	p := parcel{}
	if strings.HasPrefix(c.R.Header.Get("Content-Type"), "application/json") {
		if json.Unmarshal(body, &p) != nil {
			return refuse(400, "send a JSON object with text")
		}
	} else {
		p.Text = string(body)
	}
	if p.ID == "" {
		p.ID = c.R.Header.Get("Idempotency-Key")
	}
	if p.ID == "" && header != "" { // a copied request must not count twice
		p.ID = "sig " + header
	}
	u, err := s.self(Row{"id": d.I("user_id"), "name": d.S("who"), "timezone": d.S("timezone")}, 0)
	if err != nil {
		return refuse(500, "try again later")
	}
	in, err := u.unpack(p, "device "+d.S("id"))
	var ue platform.UserError
	if errors.As(err, &ue) {
		return refuse(422, ue.Error())
	}
	_, fresh, err := s.add(u, in)
	if err != nil {
		return refuse(500, "try again later")
	}
	if !fresh {
		return 200, Row{"day": in.Day, "stored": false}
	}
	_, _ = db.Run("UPDATE devices SET last_at=?,n=n+1 WHERE id=?", platform.Now(), d.I("id"))
	s.a.Hub.Publish(fmt.Sprintf("user:%d", u.uid), "entry", Row{"day": in.Day})
	return 201, Row{"day": in.Day, "stored": true}
}

// apiRoutes give programs access to the journal of the person who made the key, once that person allowed it.
func (s *service) apiRoutes() {
	open := func(h handler) platform.Handler {
		return func(c *ctx) error {
			u, err := s.self(c.User, c.WSID())
			if err != nil {
				return err
			}
			if !u.set.B("api") {
				return c.JSON(403, Row{"error": "the person who made this key has not opened their journal for API keys"})
			}
			c.W.Header().Set("Cache-Control", "no-store")
			return h(u, c)
		}
	}
	out := func(e Row) Row {
		r := Row{"id": e.I("id"), "day": e.S("day"), "zone": e.S("zone"), "kind": e.S("kind"), "text": e.S("text"), "place": e.S("place"), "picture": e.I("photo") > 0}
		if !e.B("whole") {
			r["at"] = time.Unix(e.I("at"), 0).In(zone(e.S("zone"))).Format(time.RFC3339)
		}
		return r
	}
	s.a.API("GET /api/v1/days/{day}", "viewer", open(func(u *self, c *ctx) error {
		day := c.R.PathValue("day")
		if day == "today" {
			day = u.today()
		}
		if _, ok := parseDay(day); !ok {
			return platform.ErrNotFound
		}
		es, err := s.entries(u, "e.day=? ORDER BY e.whole DESC,e.at,e.id", day)
		if err != nil {
			return err
		}
		sum, err := s.summary(u, day, es)
		if err != nil {
			return err
		}
		list, ls := []Row{}, []Row{}
		for _, e := range es {
			list = append(list, out(e))
		}
		for _, l := range sum.Lines {
			ls = append(ls, Row{"text": l.Text, "entries": append([]int64{}, l.From...), "own": l.Own})
		}
		return c.JSON(200, Row{"day": day, "entries": list, "summary": ls})
	}))
	s.a.API("GET /api/v1/entries/{id}", "viewer", open(func(u *self, c *ctx) error {
		es, err := s.entries(u, "e.id=?", c.ID("id"))
		if err != nil {
			return err
		}
		if len(es) == 0 {
			return platform.ErrNotFound
		}
		return c.JSON(200, out(es[0]))
	}))
	s.a.API("POST /api/v1/entries", "editor", open(func(u *self, c *ctx) error {
		p := parcel{}
		if json.NewDecoder(io.LimitReader(c.R.Body, 1<<20)).Decode(&p) != nil {
			return platform.UserError("Send a JSON object with text.")
		}
		d, err := u.unpack(p, "api")
		if err != nil {
			return err
		}
		id, fresh, err := s.add(u, d)
		if err != nil {
			return err
		}
		code := 201
		if !fresh {
			code = 200
		}
		return c.JSON(code, Row{"id": id, "day": d.Day, "stored": fresh})
	}))
	s.a.API("DELETE /api/v1/entries/{id}", "editor", open(func(u *self, c *ctx) error {
		n, err := s.drop(u, "id=?2", c.ID("id"))
		if err != nil {
			return err
		}
		if n == 0 {
			return platform.ErrNotFound
		}
		c.W.WriteHeader(204)
		return nil
	}))
}
