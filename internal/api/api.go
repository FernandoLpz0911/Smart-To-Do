// Package api turns HTTP requests into store calls. It holds the request key,
// reads the session token, and gives every error the same shape: a code, a
// sentence, and the field that was wrong.
package api

import (
	"encoding/json"
	"errors"
	"io/fs"
	"net/http"
	"os"
	"strconv"
	"strings"

	"github.com/FernandoLpz0911/smart-to-do/internal/store"
	"github.com/FernandoLpz0911/smart-to-do/internal/task"
)

type Server struct {
	db  *store.Store
	mux *http.ServeMux
}

// New builds the server. web is the page's files (index.html and its assets);
// pass nil to run the API with no page, which the tests do.
func New(db *store.Store, web fs.FS) *Server {
	s := &Server{db: db, mux: http.NewServeMux()}
	s.mux.HandleFunc("POST /signup", s.signup)
	s.mux.HandleFunc("POST /login", s.login)
	s.mux.HandleFunc("POST /tasks", s.auth(s.addTask))
	s.mux.HandleFunc("GET /tasks", s.auth(s.board))
	s.mux.HandleFunc("GET /today", s.auth(s.today))
	s.mux.HandleFunc("PATCH /tasks/{id}", s.auth(s.patch))
	s.mux.HandleFunc("POST /undo", s.auth(s.undo))
	s.mux.HandleFunc("GET /export", s.auth(s.export))
	s.mux.HandleFunc("GET /demo", s.demo)
	if web != nil {
		s.mux.Handle("GET /", http.FileServerFS(web))
	}
	return s
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) { s.mux.ServeHTTP(w, r) }

// demo tells the page whether this is the public demo, and if so the shared
// account to log in with, so a visitor can try it in one tap. It reveals nothing
// a real deployment (DEMO unset) would want kept quiet.
func (s *Server) demo(w http.ResponseWriter, r *http.Request) {
	if os.Getenv("DEMO") != "1" {
		writeJSON(w, http.StatusOK, map[string]any{"enabled": false})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"enabled":  true,
		"email":    demoEmail(),
		"password": demoPassword(),
	})
}

func demoEmail() string {
	if v := os.Getenv("DEMO_EMAIL"); v != "" {
		return v
	}
	return "demo@smart-to-do.app"
}

func demoPassword() string {
	if v := os.Getenv("DEMO_PASSWORD"); v != "" {
		return v
	}
	return "demopass123"
}

type apiError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
	Field   string `json:"field,omitempty"`
}

func fail(w http.ResponseWriter, status int, code, message, field string) {
	writeJSON(w, status, map[string]any{"error": apiError{Code: code, Message: message, Field: field}})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

type ctxKey int

const userKey ctxKey = 0

// auth wraps a handler so it runs only with a valid session token, which it
// puts on the request context.
func (s *Server) auth(next func(http.ResponseWriter, *http.Request, store.User)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		token := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		token = strings.TrimSpace(token)
		if token == "" {
			fail(w, http.StatusUnauthorized, "no_token", "sign in first", "")
			return
		}
		u, err := s.db.UserByToken(r.Context(), token)
		if err != nil {
			fail(w, http.StatusUnauthorized, "bad_token", "sign in again", "")
			return
		}
		next(w, r, u)
	}
}

func decode(r *http.Request, v any) error {
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	return dec.Decode(v)
}

func (s *Server) signup(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Email    string `json:"email"`
		Password string `json:"password"`
		TimeZone string `json:"time_zone"`
	}
	if err := decode(r, &in); err != nil {
		fail(w, http.StatusBadRequest, "bad_json", "could not read the request", "")
		return
	}
	id, err := s.db.Signup(r.Context(), in.Email, in.Password, in.TimeZone)
	if errors.Is(err, store.ErrEmailTaken) {
		fail(w, http.StatusConflict, "email_taken", err.Error(), "email")
		return
	}
	if err != nil {
		fail(w, http.StatusBadRequest, "bad_signup", err.Error(), "")
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"user_id": id})
}

func (s *Server) login(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Email    string `json:"email"`
		Password string `json:"password"`
	}
	if err := decode(r, &in); err != nil {
		fail(w, http.StatusBadRequest, "bad_json", "could not read the request", "")
		return
	}
	token, err := s.db.Login(r.Context(), in.Email, in.Password)
	if err != nil {
		fail(w, http.StatusUnauthorized, "bad_login", "wrong email or password", "")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"token": token})
}

func (s *Server) addTask(w http.ResponseWriter, r *http.Request, u store.User) {
	key := strings.TrimSpace(r.Header.Get("Idempotency-Key"))
	if key == "" {
		fail(w, http.StatusBadRequest, "no_key", "send an Idempotency-Key header", "")
		return
	}
	var in struct {
		Text string `json:"text"`
	}
	if err := decode(r, &in); err != nil {
		fail(w, http.StatusBadRequest, "bad_json", "could not read the request", "")
		return
	}
	t, err := s.db.AddTask(r.Context(), u, key, in.Text)
	switch {
	case errors.Is(err, store.ErrEmptyTitle):
		fail(w, http.StatusBadRequest, "empty_title", err.Error(), "text")
	case errors.Is(err, store.ErrKeyReused):
		fail(w, http.StatusConflict, "key_reused", err.Error(), "")
	case errors.Is(err, store.ErrBadRepeat):
		fail(w, http.StatusBadRequest, "bad_repeat", err.Error(), "text")
	case err != nil:
		fail(w, http.StatusInternalServerError, "server", "something went wrong", "")
	default:
		writeJSON(w, http.StatusCreated, t)
	}
}

func (s *Server) board(w http.ResponseWriter, r *http.Request, u store.User) {
	b, err := s.db.Board(r.Context(), u)
	if err != nil {
		fail(w, http.StatusInternalServerError, "server", "something went wrong", "")
		return
	}
	writeJSON(w, http.StatusOK, b)
}

func (s *Server) today(w http.ResponseWriter, r *http.Request, u store.User) {
	tasks, waiting, err := s.db.Today(r.Context(), u)
	if err != nil {
		fail(w, http.StatusInternalServerError, "server", "something went wrong", "")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"tasks": tasks, "waiting": waiting})
}

func (s *Server) patch(w http.ResponseWriter, r *http.Request, u store.User) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		fail(w, http.StatusBadRequest, "bad_id", "the task id is not a number", "id")
		return
	}
	var in struct {
		Title *string `json:"title"`
		State *string `json:"state"`
	}
	if err := decode(r, &in); err != nil {
		fail(w, http.StatusBadRequest, "bad_json", "could not read the request", "")
		return
	}
	t, err := s.db.Patch(r.Context(), u, id, in.Title, in.State)
	switch {
	case errors.Is(err, store.ErrNotFound):
		fail(w, http.StatusNotFound, "not_found", "no such task", "id")
	case errors.Is(err, task.ErrTodayFull):
		fail(w, http.StatusConflict, "today_full", "today already holds three tasks", "state")
	case errors.Is(err, task.ErrUnknownState):
		fail(w, http.StatusBadRequest, "bad_state", "unknown state", "state")
	case errors.Is(err, store.ErrEmptyTitle):
		fail(w, http.StatusBadRequest, "empty_title", "a task needs a title", "title")
	case err != nil:
		fail(w, http.StatusInternalServerError, "server", "something went wrong", "")
	default:
		writeJSON(w, http.StatusOK, t)
	}
}

func (s *Server) undo(w http.ResponseWriter, r *http.Request, u store.User) {
	t, err := s.db.Undo(r.Context(), u)
	switch {
	case errors.Is(err, store.ErrNothingToUndo):
		fail(w, http.StatusBadRequest, "nothing_to_undo", "there is nothing to undo", "")
	case errors.Is(err, task.ErrChanged):
		fail(w, http.StatusConflict, "changed", "the task changed since that action", "")
	case err != nil:
		fail(w, http.StatusInternalServerError, "server", "something went wrong", "")
	default:
		writeJSON(w, http.StatusOK, t)
	}
}

func (s *Server) export(w http.ResponseWriter, r *http.Request, u store.User) {
	out, err := s.db.Export(r.Context(), u)
	if err != nil {
		fail(w, http.StatusInternalServerError, "server", "something went wrong", "")
		return
	}
	w.Header().Set("Content-Disposition", `attachment; filename="smart-to-do.json"`)
	writeJSON(w, http.StatusOK, out)
}
