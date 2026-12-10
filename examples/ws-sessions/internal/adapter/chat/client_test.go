package chat

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestMeReturnsUserID(t *testing.T) {
	var gotCookie string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/me" {
			http.NotFound(w, r)
			return
		}
		c, err := r.Cookie("session")
		if err == nil && c != nil {
			gotCookie = c.Value
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"user_id":"u-123"}`))
	}))
	defer srv.Close()

	client, err := New(srv.URL, "session")
	if err != nil {
		t.Fatalf("new: %v", err)
	}

	userID, err := client.Me(context.Background(), "tok-abc")
	if err != nil {
		t.Fatalf("me: %v", err)
	}
	if userID != "u-123" {
		t.Fatalf("user id = %q, want u-123", userID)
	}
	if gotCookie != "tok-abc" {
		t.Fatalf("chat-server received cookie %q, want tok-abc", gotCookie)
	}
}

func TestMeMissingCookieUnauthorized(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, err := r.Cookie("session"); err != nil {
			http.Error(w, "no session", http.StatusUnauthorized)
			return
		}
		_, _ = w.Write([]byte(`{"user_id":"u"}`))
	}))
	defer srv.Close()

	client, err := New(srv.URL, "session")
	if err != nil {
		t.Fatalf("new: %v", err)
	}

	_, err = client.Authenticate(context.Background(), requestWithoutCookie())
	if !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("authenticate = %v, want ErrUnauthorized", err)
	}
}

func TestMeUnauthorizedUpstream(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "invalid session", http.StatusUnauthorized)
	}))
	defer srv.Close()

	client, err := New(srv.URL, "session")
	if err != nil {
		t.Fatalf("new: %v", err)
	}

	_, err = client.Me(context.Background(), "bad")
	if !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("me = %v, want ErrUnauthorized", err)
	}
}

func TestMeUpstreamError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "boom", http.StatusInternalServerError)
	}))
	defer srv.Close()

	client, err := New(srv.URL, "session")
	if err != nil {
		t.Fatalf("new: %v", err)
	}

	_, err = client.Me(context.Background(), "tok")
	if !errors.Is(err, ErrUpstream) {
		t.Fatalf("me = %v, want ErrUpstream", err)
	}
}

func TestMeDoesNotFollowRedirect(t *testing.T) {
	stealHit := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/me":
			http.Redirect(w, r, "/steal", http.StatusFound)
		case "/steal":
			stealHit++
			if _, err := r.Cookie("session"); err == nil {
				t.Error("session cookie forwarded to redirect target")
			}
			_, _ = w.Write([]byte("nope"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	client, err := New(srv.URL, "session")
	if err != nil {
		t.Fatalf("new: %v", err)
	}

	_, err = client.Me(context.Background(), "secret")
	if err == nil {
		t.Fatal("a redirect from /me must be rejected, not followed")
	}
	if stealHit != 0 {
		t.Fatalf("redirect target was hit %d times; credentials must not be followed", stealHit)
	}
}

func TestRedirectToOtherHostNotFollowed(t *testing.T) {
	otherHit := 0
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		otherHit++
		_, _ = w.Write([]byte("should not be reached"))
	}))
	defer other.Close()

	chat := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, other.URL+"/steal", http.StatusFound)
	}))
	defer chat.Close()

	client, err := New(chat.URL, "session")
	if err != nil {
		t.Fatalf("new: %v", err)
	}

	_, err = client.Me(context.Background(), "secret")
	if err == nil {
		t.Fatal("a redirect to another host must not be followed")
	}
	if otherHit != 0 {
		t.Fatalf("other host was hit %d times; redirect must not be followed", otherHit)
	}
}

func requestWithoutCookie() *http.Request {
	return httptest.NewRequest(http.MethodGet, "/ws", nil)
}
