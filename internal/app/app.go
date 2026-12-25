package app

import (
	"context"
	"database/sql"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"sync/atomic"
	"time"

	"github.com/imranbru99/bee-ai-alternative-source-code/internal/agent"
	"github.com/imranbru99/bee-ai-alternative-source-code/internal/platform"
)

type (
	// Row is a database record.
	Row = platform.Row
	ctx = platform.Ctx
)

// Everything in these tables belongs to one person. Every query has to name the user.
const schema = `
CREATE TABLE IF NOT EXISTS journals(user_id INTEGER PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE, turn INTEGER NOT NULL DEFAULT 3, mood INTEGER NOT NULL DEFAULT 0, lock INTEGER NOT NULL DEFAULT 20, helper TEXT NOT NULL DEFAULT '', helper_ws INTEGER NOT NULL DEFAULT 0, nightly INTEGER NOT NULL DEFAULT 0, made TEXT NOT NULL DEFAULT '', nudge TEXT NOT NULL DEFAULT '', nudged TEXT NOT NULL DEFAULT '', api INTEGER NOT NULL DEFAULT 0);
CREATE TABLE IF NOT EXISTS unlocks(session TEXT PRIMARY KEY REFERENCES sessions(token) ON DELETE CASCADE, last INTEGER NOT NULL);
CREATE TABLE IF NOT EXISTS imports(id INTEGER PRIMARY KEY AUTOINCREMENT, user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE, name TEXT NOT NULL, n INTEGER NOT NULL DEFAULT 0, created_at INTEGER NOT NULL);
CREATE TABLE IF NOT EXISTS entries(id INTEGER PRIMARY KEY AUTOINCREMENT, user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE, day TEXT NOT NULL, at INTEGER NOT NULL, zone TEXT NOT NULL, whole INTEGER NOT NULL DEFAULT 0, kind TEXT NOT NULL DEFAULT 'note', text TEXT NOT NULL, place TEXT NOT NULL DEFAULT '', ref TEXT NOT NULL DEFAULT '', import_id INTEGER NOT NULL DEFAULT 0, version INTEGER NOT NULL DEFAULT 1, created_at INTEGER NOT NULL);
CREATE INDEX IF NOT EXISTS ix_entries ON entries(user_id,day,at);
CREATE UNIQUE INDEX IF NOT EXISTS ix_entries_ref ON entries(user_id,ref) WHERE ref<>'';
CREATE TABLE IF NOT EXISTS photos(id INTEGER PRIMARY KEY AUTOINCREMENT, user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE, entry_id INTEGER NOT NULL UNIQUE REFERENCES entries(id) ON DELETE CASCADE, w INTEGER NOT NULL, h INTEGER NOT NULL, data BLOB NOT NULL);
CREATE TABLE IF NOT EXISTS days(user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE, day TEXT NOT NULL, state TEXT NOT NULL DEFAULT 'auto', engine TEXT NOT NULL DEFAULT '', seen INTEGER NOT NULL DEFAULT 0, mood INTEGER NOT NULL DEFAULT 0, PRIMARY KEY(user_id,day));
CREATE TABLE IF NOT EXISTS sentences(id INTEGER PRIMARY KEY AUTOINCREMENT, user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE, day TEXT NOT NULL, pos INTEGER NOT NULL, text TEXT NOT NULL, own INTEGER NOT NULL DEFAULT 0);
CREATE INDEX IF NOT EXISTS ix_sentences ON sentences(user_id,day,pos);
CREATE TABLE IF NOT EXISTS sources(sentence_id INTEGER NOT NULL REFERENCES sentences(id) ON DELETE CASCADE, entry_id INTEGER NOT NULL REFERENCES entries(id) ON DELETE CASCADE, PRIMARY KEY(sentence_id,entry_id));
CREATE INDEX IF NOT EXISTS ix_sources ON sources(entry_id);
CREATE TABLE IF NOT EXISTS finds(id INTEGER PRIMARY KEY AUTOINCREMENT, user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE, kind TEXT NOT NULL, text TEXT NOT NULL, mark TEXT NOT NULL, state TEXT NOT NULL DEFAULT 'new', entry_id INTEGER REFERENCES entries(id) ON DELETE CASCADE, quote TEXT NOT NULL DEFAULT '', due TEXT NOT NULL DEFAULT '', done_day TEXT NOT NULL DEFAULT '', created_at INTEGER NOT NULL, UNIQUE(user_id,kind,mark));
CREATE INDEX IF NOT EXISTS ix_finds ON finds(entry_id);
CREATE TABLE IF NOT EXISTS people(id INTEGER PRIMARY KEY AUTOINCREMENT, user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE, name TEXT NOT NULL, mark TEXT NOT NULL, note TEXT NOT NULL DEFAULT '', state TEXT NOT NULL DEFAULT 'new', created_at INTEGER NOT NULL, UNIQUE(user_id,mark));
CREATE TABLE IF NOT EXISTS mentions(entry_id INTEGER NOT NULL REFERENCES entries(id) ON DELETE CASCADE, person_id INTEGER NOT NULL REFERENCES people(id) ON DELETE CASCADE, PRIMARY KEY(entry_id,person_id));
CREATE INDEX IF NOT EXISTS ix_mentions ON mentions(person_id);
CREATE TABLE IF NOT EXISTS refused(user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE, mark TEXT NOT NULL, PRIMARY KEY(user_id,mark));
CREATE TABLE IF NOT EXISTS habits(id INTEGER PRIMARY KEY AUTOINCREMENT, user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE, name TEXT NOT NULL, why TEXT NOT NULL DEFAULT '', resting INTEGER NOT NULL DEFAULT 0, created_at INTEGER NOT NULL);
CREATE TABLE IF NOT EXISTS ticks(habit_id INTEGER NOT NULL REFERENCES habits(id) ON DELETE CASCADE, user_id INTEGER NOT NULL, day TEXT NOT NULL, PRIMARY KEY(habit_id,day));
CREATE TABLE IF NOT EXISTS shares(id INTEGER PRIMARY KEY AUTOINCREMENT, user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE, workspace_id INTEGER NOT NULL, to_user INTEGER REFERENCES users(id) ON DELETE CASCADE, day TEXT NOT NULL, summary INTEGER NOT NULL DEFAULT 0, token TEXT NOT NULL DEFAULT '', hash TEXT NOT NULL DEFAULT '', until INTEGER NOT NULL, created_at INTEGER NOT NULL);
CREATE INDEX IF NOT EXISTS ix_shares ON shares(to_user);
CREATE TABLE IF NOT EXISTS shared_entries(share_id INTEGER NOT NULL REFERENCES shares(id) ON DELETE CASCADE, entry_id INTEGER NOT NULL REFERENCES entries(id) ON DELETE CASCADE, PRIMARY KEY(share_id,entry_id));
CREATE TABLE IF NOT EXISTS devices(id INTEGER PRIMARY KEY AUTOINCREMENT, user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE, name TEXT NOT NULL, address TEXT NOT NULL UNIQUE, secret TEXT NOT NULL, signed INTEGER NOT NULL DEFAULT 0, last_at INTEGER NOT NULL DEFAULT 0, n INTEGER NOT NULL DEFAULT 0, created_at INTEGER NOT NULL);
CREATE TABLE IF NOT EXISTS parcels(id TEXT NOT NULL, user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE, n INTEGER NOT NULL, data BLOB NOT NULL, created_at INTEGER NOT NULL, PRIMARY KEY(id,n));
CREATE VIRTUAL TABLE IF NOT EXISTS words USING fts5(text, place, tokenize='unicode61 remove_diacritics 2');
CREATE TRIGGER IF NOT EXISTS entries_in AFTER INSERT ON entries BEGIN INSERT INTO words(rowid,text,place) VALUES(new.id,new.text,new.place); END;
CREATE TRIGGER IF NOT EXISTS entries_out AFTER DELETE ON entries BEGIN DELETE FROM words WHERE rowid=old.id; END;
CREATE TRIGGER IF NOT EXISTS entries_new AFTER UPDATE OF text,place ON entries BEGIN UPDATE words SET text=new.text, place=new.place WHERE rowid=new.id; END;
`

type service struct {
	a    *platform.App
	desk chan struct{} // places for summaries written at night
	wipe atomic.Bool   // the log may still hold deleted text
}

func newService(a *platform.App) *service { return &service{a: a, desk: make(chan struct{}, 4)} }

// Setup registers modules, pages and the background work.
func Setup(bg context.Context, a *platform.App) error {
	s := newService(a)
	if err := s.setup(); err != nil {
		return err
	}
	s.wipe.Store(true) // the last run may have ended before its log was emptied
	a.Every(bg, 2*time.Second, func(context.Context) { s.settleLater() })
	a.Every(bg, 20*time.Second, func(context.Context) { s.nudge(time.Now()) })
	a.Every(bg, 30*time.Second, func(x context.Context) { s.nightly(x, time.Now()) })
	a.Every(bg, time.Hour, func(context.Context) { s.tidy(time.Now()) })
	return nil
}

func (s *service) setup() error {
	for _, m := range s.modules() {
		if err := s.a.AddResource(m); err != nil {
			return err
		}
	}
	if _, err := s.a.DB.Exec(schema); err != nil {
		return err
	}
	// removed words are overwritten in the search index, not only marked as gone
	if _, err := s.a.DB.Exec("INSERT INTO words(words,rank) VALUES('secure-delete',1)"); err != nil {
		return err
	}
	s.routes()
	s.a.Starter = s.starter
	return nil
}

func (s *service) modules() []*platform.Resource {
	return []*platform.Resource{
		{Key: "questions", Title: "Questions", Singular: "question", Order: "id", Desc: "One of these appears above an empty page each day. Everyone in the workspace sees the questions, nobody sees the answers.", Fields: []platform.Field{
			{Name: "name", Label: "Question", Type: "text", Required: true, List: true},
			{Name: "status", Label: "Status", Type: "select", Options: []string{"active", "resting"}, Default: "active", List: true},
		}},
		{Key: "helplines", Title: "Local help", Singular: "contact", Write: "manager", Order: "id", Desc: "Shown to a person when their own entry suggests that they are in danger. Nobody else is told. Check numbers and hours regularly.", Fields: []platform.Field{
			{Name: "name", Label: "Name", Type: "text", Required: true, List: true},
			{Name: "region", Label: "Country or region", Type: "text", List: true},
			{Name: "contact", Label: "Phone or message", Type: "text", Required: true, List: true},
			{Name: "url", Label: "Website", Type: "url"},
			{Name: "hours", Label: "Hours", Type: "text", List: true},
		}},
	}
}

func (s *service) starter(ws, owner int64) error {
	base := func(r Row) Row {
		r["workspace_id"], r["created_by"], r["created_at"] = ws, owner, platform.Now()
		return r
	}
	for _, q := range []string{"What was quieter than you expected?", "Who did you talk to today?", "What would you like to find again in a year?", "What did you do with your hands today?", "Where were you when the light changed?", "What did you leave for tomorrow on purpose?", "What tasted good?"} {
		if _, err := s.a.DB.Insert("questions", base(Row{"name": q, "status": "active"})); err != nil {
			return err
		}
	}
	for _, h := range [][5]string{{"Find a Helpline", "Worldwide directory", "findahelpline.com", "https://findahelpline.com", "See website"}, {"988 Suicide & Crisis Lifeline", "United States", "Call or text 988", "https://988lifeline.org", "All day, every day"}, {"Samaritans", "UK and Ireland", "116 123", "https://www.samaritans.org", "All day, every day"}} {
		if _, err := s.a.DB.Insert("helplines", base(Row{"name": h[0], "region": h[1], "contact": h[2], "url": h[3], "hours": h[4]})); err != nil {
			return err
		}
	}
	return nil
}

// self is the person whose journal is open.
type self struct {
	uid, ws int64
	name    string
	set     Row
	loc     *time.Location
	now     time.Time
}

func (s *service) self(user Row, ws int64) (*self, error) {
	uid := user.I("id")
	if _, err := s.a.DB.Run("INSERT INTO journals(user_id) VALUES(?) ON CONFLICT DO NOTHING", uid); err != nil {
		return nil, err
	}
	set, err := s.a.DB.One("SELECT * FROM journals WHERE user_id=?", uid)
	if err != nil || set == nil {
		return nil, fmt.Errorf("journal of %d: %w", uid, err)
	}
	return &self{uid: uid, ws: ws, name: user.S("name"), set: set, loc: zone(user.S("timezone")), now: time.Now()}, nil
}

func (u *self) turn() int     { return int(u.set.I("turn")) }
func (u *self) today() string { return dayOf(u.now, u.loc, u.turn()) }

type handler func(*self, *ctx) error

// mine registers a page of the journal: only for its owner, only while it is unlocked, and never kept by a cache.
func (s *service) mine(pattern string, h handler) {
	s.a.Member(pattern, "viewer", func(c *ctx) error {
		u, err := s.self(c.User, c.WSID())
		if err != nil {
			return err
		}
		c.W.Header().Set("Cache-Control", "no-store")
		if open, err := s.open(u, c); err != nil {
			return err
		} else if !open {
			if c.R.Method == http.MethodGet && c.R.Header.Get("X-Quiet") == "" {
				return c.Go("/app/locked?next="+url.QueryEscape(c.R.URL.Path), "")
			}
			c.W.WriteHeader(http.StatusLocked)
			return c.Render("error", Row{"Title": "Your journal is locked", "Text": "Nothing was changed. Unlock your journal and try again.", "Code": 423})
		}
		return h(u, c)
	})
}

// page renders a page of the journal with the values that every such page needs.
func (s *service) page(u *self, c *ctx, name string, d Row) error {
	d["Lock"], d["Zone"], d["Today"] = u.set.I("lock"), u.loc.String(), u.today()
	d["Asks"] = s.a.DB.Int("SELECT (SELECT COUNT(*) FROM finds WHERE user_id=?1 AND state='new')+(SELECT COUNT(*) FROM people WHERE user_id=?1 AND state='new')", u.uid)
	return c.Render(name, d)
}

func (s *service) routes() {
	s.dayRoutes()
	s.lockRoutes()
	s.findRoutes()
	s.lookRoutes()
	s.habitRoutes()
	s.shareRoutes()
	s.deviceRoutes()
	s.moveRoutes()
	s.settingRoutes()
	s.apiRoutes()
}

// secure runs fn in a transaction on a connection that overwrites what it deletes, and then
// empties the write-ahead log, so that removed words do not stay readable in the database files.
func (s *service) secure(fn func(*sql.Tx) error) error {
	bg := context.Background()
	conn, err := s.a.DB.Conn(bg)
	if err != nil {
		return err
	}
	defer conn.Close()
	if _, err := conn.ExecContext(bg, "PRAGMA secure_delete=ON"); err != nil {
		return err
	}
	tx, err := conn.BeginTx(bg, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if err := fn(tx); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	s.wipe.Store(true)
	s.settle(conn)
	return nil
}

// settle empties the write-ahead log after a deletion. While somebody is reading an older state
// this is not possible: it gives up quickly, and the background task tries again.
func (s *service) settle(conn *sql.Conn) {
	if !s.wipe.Swap(false) {
		return
	}
	bg := context.Background()
	busy, n, done := 1, 0, 0
	_, err := conn.ExecContext(bg, "PRAGMA busy_timeout=200")
	if err == nil {
		err = conn.QueryRowContext(bg, "PRAGMA wal_checkpoint(TRUNCATE)").Scan(&busy, &n, &done)
	}
	if err != nil || busy != 0 {
		s.wipe.Store(true)
	}
	_, _ = conn.ExecContext(bg, "PRAGMA busy_timeout=8000")
}

// settleLater is the background part of settle.
func (s *service) settleLater() {
	if !s.wipe.Load() {
		return
	}
	conn, err := s.a.DB.Conn(context.Background())
	if err != nil {
		return
	}
	defer conn.Close()
	s.settle(conn)
}

func execAll(tx *sql.Tx, qs []string, args ...any) error {
	for _, q := range qs {
		if _, err := tx.Exec(q, args...); err != nil {
			return err
		}
	}
	return nil
}

// txInsert adds a record inside a transaction. Column names come from code.
func txInsert(tx *sql.Tx, table string, r Row) (int64, error) {
	cols, marks, args := []string{}, []string{}, []any{}
	for k, v := range r {
		cols, marks, args = append(cols, k), append(marks, "?"), append(args, v)
	}
	res, err := tx.Exec("INSERT INTO "+table+"("+strings.Join(cols, ",")+") VALUES("+strings.Join(marks, ",")+")", args...)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// model returns the endpoint of a workspace, or the shared one of the server.
func (s *service) model(ws int64) agent.Model {
	t := .3
	w, _ := s.a.DB.One("SELECT * FROM workspaces WHERE id=?", ws)
	if w.S("llm_base") != "" && w.S("llm_model") != "" {
		return agent.Model{Base: w.S("llm_base"), Name: w.S("llm_model"), Key: s.a.Open(w.S("llm_key")), AllowPrivate: s.a.Cfg.AllowPrivateNet, Temperature: &t, MaxTokens: 1500}
	}
	return agent.Model{Base: s.a.Cfg.LLMBase, Name: s.a.Cfg.LLMModel, Key: s.a.Cfg.LLMKey, AllowPrivate: true, Temperature: &t, MaxTokens: 1500}
}

// host is what a person agrees to: the machine that would receive their entries, and the model.
func host(m agent.Model) string {
	if !m.Ready() {
		return ""
	}
	h := "an unknown address"
	if p, err := url.Parse(m.Base); err == nil && p.Host != "" {
		h = p.Host
	}
	return m.Name + " at " + h
}

// helper returns the model when the person agreed to exactly this one in this workspace.
func (s *service) helper(u *self) (agent.Model, bool) {
	m := s.model(u.ws)
	return m, m.Ready() && u.set.S("helper") == host(m) && u.set.I("helper_ws") == u.ws
}
