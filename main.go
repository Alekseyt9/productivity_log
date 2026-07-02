package main

import (
	"database/sql"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

const dbFile = "productivity.sqlite"

type app struct {
	db *sql.DB
}

type tag struct {
	ID        int64  `json:"id"`
	Kind      string `json:"kind"`
	Text      string `json:"text"`
	CreatedAt string `json:"createdAt"`
}

type entry struct {
	ID        int64  `json:"id"`
	Kind      string `json:"kind"`
	Text      string `json:"text"`
	Day       string `json:"day"`
	CreatedAt string `json:"createdAt"`
}

type session struct {
	ID        int64  `json:"id"`
	Day       string `json:"day"`
	StartedAt string `json:"startedAt"`
}

type stateResponse struct {
	Session session `json:"session"`
	Tags    []tag   `json:"tags"`
	Entries []entry `json:"entries"`
}

type textRequest struct {
	Kind string `json:"kind"`
	Text string `json:"text"`
}

func main() {
	addr := flag.String("addr", "127.0.0.1:8080", "HTTP server address")
	flag.Parse()

	db, err := openDB(dbFile)
	if err != nil {
		log.Fatal(err)
	}
	defer db.Close()

	a := &app{db: db}
	mux := http.NewServeMux()
	mux.Handle("/static/", noCache(http.StripPrefix("/static/", http.FileServer(http.Dir("static")))))
	mux.HandleFunc("/api/state", a.handleState)
	mux.HandleFunc("/api/tags", a.handleTags)
	mux.HandleFunc("/api/tags/", a.handleTagByID)
	mux.HandleFunc("/api/entries", a.handleEntries)
	mux.HandleFunc("/api/entries/", a.handleEntryByID)
	mux.HandleFunc("/api/reset", a.handleReset)
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/static/", http.StatusFound)
	})

	server := &http.Server{
		Addr:              *addr,
		Handler:           mux,
		ReadHeaderTimeout: 5 * time.Second,
	}

	fmt.Printf("Productivity tracker: http://%s/static/\n", *addr)
	log.Fatal(server.ListenAndServe())
}

func openDB(path string) (*sql.DB, error) {
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, err
	}

	db.SetMaxOpenConns(1)
	if _, err := db.Exec(`PRAGMA foreign_keys = ON;`); err != nil {
		return nil, err
	}
	if err := migrate(db); err != nil {
		return nil, err
	}
	if err := seedTags(db); err != nil {
		return nil, err
	}
	if _, err := activeSession(db); err != nil {
		return nil, err
	}

	return db, nil
}

func migrate(db *sql.DB) error {
	_, err := db.Exec(`
CREATE TABLE IF NOT EXISTS tags (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	kind TEXT NOT NULL CHECK (kind IN ('patterns', 'antipatterns')),
	text TEXT NOT NULL,
	active INTEGER NOT NULL DEFAULT 1,
	created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
	UNIQUE(kind, text)
);

CREATE TABLE IF NOT EXISTS sessions (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	day TEXT NOT NULL,
	started_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
	archived_at TEXT
);

CREATE TABLE IF NOT EXISTS entries (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	session_id INTEGER NOT NULL REFERENCES sessions(id) ON DELETE CASCADE,
	kind TEXT NOT NULL CHECK (kind IN ('patterns', 'antipatterns')),
	text TEXT NOT NULL,
	day TEXT NOT NULL,
	created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now'))
);
`)
	return err
}

func seedTags(db *sql.DB) error {
	defaults := map[string][]string{
		"patterns": {
			"внимание на полчаса на одной задаче, и не переключался",
			"5 минутный отдых",
			"обсудил письменно свою текущую проблему",
			"запланировал письменно шаги по текущей задаче",
			"без спешки делал простую задачу",
			"сделал мало, но больших задач",
			"вытерпел скуку, не отвлекся на нерабочий вопрос в течении рабочего дня",
			"записать что вызвало любопытство и опять переключиться на текущую задачу",
			"максимально кратко ответил на вопрос",
			"смог отказаться от очередной задачи, если уже много задач",
			"перенес типа срочную таску на другой день",
			"отказался затащить и переключился на важную но скучную таску",
		},
		"antipatterns": {
			"отвлекся на чат, стал смотреть сообщения",
			"переключился на срочный ревью мр",
			"переключился на срочную помощь",
			"делаю 2 или больше задачи параллельно",
			"спешил при выполнении простой задачи",
			"штраф за продуктивность, когда сделал много мелких задач - распыление",
			"отвлекся на нерабочий вопрос в течении рабочего дня",
			"что-то быстренько посмотреть из любопытства",
			"слишком подробно ответил на вопрос",
			"взял очередную задачу не подумав, что время уже забито",
			"согласился взять срочную таску и не обсудил перенос текущих тасок",
			"решил что сейчас затащу и всем покажу",
		},
	}

	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	stmt, err := tx.Prepare(`INSERT OR IGNORE INTO tags (kind, text) VALUES (?, ?)`)
	if err != nil {
		return err
	}
	defer stmt.Close()

	for kind, texts := range defaults {
		for _, text := range texts {
			if _, err := stmt.Exec(kind, text); err != nil {
				return err
			}
		}
	}

	return tx.Commit()
}

func (a *app) handleState(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		methodNotAllowed(w)
		return
	}

	s, err := activeSession(a.db)
	if err != nil {
		writeError(w, err)
		return
	}
	tags, err := listTags(a.db)
	if err != nil {
		writeError(w, err)
		return
	}
	entries, err := listEntries(a.db, s.ID)
	if err != nil {
		writeError(w, err)
		return
	}

	writeJSON(w, http.StatusOK, stateResponse{Session: s, Tags: tags, Entries: entries})
}

func (a *app) handleTags(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		methodNotAllowed(w)
		return
	}

	req, err := readTextRequest(r)
	if err != nil {
		writeBadRequest(w, err.Error())
		return
	}

	row := a.db.QueryRow(`
INSERT INTO tags (kind, text, active) VALUES (?, ?, 1)
ON CONFLICT(kind, text) DO UPDATE SET active = 1
RETURNING id, kind, text, created_at
`, req.Kind, req.Text)

	var created tag
	if err := row.Scan(&created.ID, &created.Kind, &created.Text, &created.CreatedAt); err != nil {
		writeError(w, err)
		return
	}

	writeJSON(w, http.StatusCreated, created)
}

func (a *app) handleTagByID(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodDelete {
		methodNotAllowed(w)
		return
	}

	id, err := idFromPath(r.URL.Path, "/api/tags/")
	if err != nil {
		writeBadRequest(w, "bad tag id")
		return
	}
	if _, err := a.db.Exec(`UPDATE tags SET active = 0 WHERE id = ?`, id); err != nil {
		writeError(w, err)
		return
	}

	w.WriteHeader(http.StatusNoContent)
}

func (a *app) handleEntries(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		methodNotAllowed(w)
		return
	}

	req, err := readTextRequest(r)
	if err != nil {
		writeBadRequest(w, err.Error())
		return
	}
	s, err := activeSession(a.db)
	if err != nil {
		writeError(w, err)
		return
	}

	row := a.db.QueryRow(`
INSERT INTO entries (session_id, kind, text, day) VALUES (?, ?, ?, ?)
RETURNING id, kind, text, day, created_at
`, s.ID, req.Kind, req.Text, s.Day)

	var created entry
	if err := row.Scan(&created.ID, &created.Kind, &created.Text, &created.Day, &created.CreatedAt); err != nil {
		writeError(w, err)
		return
	}

	writeJSON(w, http.StatusCreated, created)
}

func (a *app) handleEntryByID(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodDelete {
		methodNotAllowed(w)
		return
	}

	id, err := idFromPath(r.URL.Path, "/api/entries/")
	if err != nil {
		writeBadRequest(w, "bad entry id")
		return
	}
	if _, err := a.db.Exec(`DELETE FROM entries WHERE id = ?`, id); err != nil {
		writeError(w, err)
		return
	}

	w.WriteHeader(http.StatusNoContent)
}

func (a *app) handleReset(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		methodNotAllowed(w)
		return
	}

	tx, err := a.db.Begin()
	if err != nil {
		writeError(w, err)
		return
	}
	defer tx.Rollback()

	if _, err := tx.Exec(`UPDATE sessions SET archived_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now') WHERE archived_at IS NULL`); err != nil {
		writeError(w, err)
		return
	}
	day := time.Now().Format("2006-01-02")
	row := tx.QueryRow(`INSERT INTO sessions (day) VALUES (?) RETURNING id, day, started_at`, day)
	var s session
	if err := row.Scan(&s.ID, &s.Day, &s.StartedAt); err != nil {
		writeError(w, err)
		return
	}
	if err := tx.Commit(); err != nil {
		writeError(w, err)
		return
	}

	tags, err := listTags(a.db)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, stateResponse{Session: s, Tags: tags, Entries: []entry{}})
}

func activeSession(db *sql.DB) (session, error) {
	var s session
	row := db.QueryRow(`SELECT id, day, started_at FROM sessions WHERE archived_at IS NULL ORDER BY id DESC LIMIT 1`)
	err := row.Scan(&s.ID, &s.Day, &s.StartedAt)
	if err == nil {
		return s, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return s, err
	}

	day := time.Now().Format("2006-01-02")
	row = db.QueryRow(`INSERT INTO sessions (day) VALUES (?) RETURNING id, day, started_at`, day)
	err = row.Scan(&s.ID, &s.Day, &s.StartedAt)
	return s, err
}

func listTags(db *sql.DB) ([]tag, error) {
	rows, err := db.Query(`SELECT id, kind, text, created_at FROM tags WHERE active = 1 ORDER BY kind, id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var tags []tag
	for rows.Next() {
		var t tag
		if err := rows.Scan(&t.ID, &t.Kind, &t.Text, &t.CreatedAt); err != nil {
			return nil, err
		}
		tags = append(tags, t)
	}
	return tags, rows.Err()
}

func listEntries(db *sql.DB, sessionID int64) ([]entry, error) {
	rows, err := db.Query(`
SELECT id, kind, text, day, created_at
FROM entries
WHERE session_id = ?
ORDER BY id DESC
`, sessionID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var entries []entry
	for rows.Next() {
		var e entry
		if err := rows.Scan(&e.ID, &e.Kind, &e.Text, &e.Day, &e.CreatedAt); err != nil {
			return nil, err
		}
		entries = append(entries, e)
	}
	return entries, rows.Err()
}

func readTextRequest(r *http.Request) (textRequest, error) {
	defer r.Body.Close()

	var req textRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		return req, err
	}
	req.Kind = strings.TrimSpace(req.Kind)
	req.Text = strings.TrimSpace(req.Text)
	if req.Kind != "patterns" && req.Kind != "antipatterns" {
		return req, errors.New("bad kind")
	}
	if req.Text == "" {
		return req, errors.New("empty text")
	}
	return req, nil
}

func idFromPath(path, prefix string) (int64, error) {
	raw := strings.TrimPrefix(path, prefix)
	if raw == "" || strings.Contains(raw, "/") {
		return 0, errors.New("bad id")
	}
	return strconv.ParseInt(raw, 10, 64)
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func writeError(w http.ResponseWriter, err error) {
	log.Println(err)
	http.Error(w, "internal server error", http.StatusInternalServerError)
}

func writeBadRequest(w http.ResponseWriter, message string) {
	http.Error(w, message, http.StatusBadRequest)
}

func methodNotAllowed(w http.ResponseWriter) {
	http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
}

func noCache(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		next.ServeHTTP(w, r)
	})
}
