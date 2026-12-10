package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	goredis "github.com/redis/go-redis/v9"

	"example.com/ws-sessions-example/internal/adapter/chat"
	redisstore "example.com/ws-sessions-example/internal/adapter/redis"
	"example.com/ws-sessions-example/internal/app"
	"example.com/ws-sessions-example/internal/httpapi"
	"example.com/ws-sessions-example/internal/session"
)

func requiredEnv(t *testing.T, key string) string {
	t.Helper()
	value := os.Getenv(key)
	if value == "" {
		t.Fatalf("EDS_IT requires %s", key)
	}
	return value
}

func itHex(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b)
}

func TestIntegrationFourScenarios(t *testing.T) {
	if os.Getenv("EDS_IT") == "" {
		t.Skip("set EDS_IT=1 with EDS_IT_REDIS, EDS_IT_DB, EDS_IT_CHATSRC to run the real integration test")
	}

	redisAddr := requiredEnv(t, "EDS_IT_REDIS")
	dbURL := requiredEnv(t, "EDS_IT_DB")
	chatSrc := requiredEnv(t, "EDS_IT_CHATSRC")

	chatBase, stopChat := startRealChatServer(t, chatSrc, dbURL)
	defer stopChat()

	store := redisstore.New(redisAddr)
	defer func() { _ = store.Close() }()

	raw := goredis.NewClient(&goredis.Options{Addr: redisAddr, ContextTimeoutEnabled: true})
	defer func() { _ = raw.Close() }()

	authClient, err := chat.New(chatBase, "session")
	if err != nil {
		t.Fatalf("chat client: %v", err)
	}
	registry := session.NewRegistry(store, "eds-1")
	defer registry.Close(context.Background())
	handler := httpapi.New(httpapi.Deps{
		Auth:     app.New(authClient),
		Registry: registry,
		Upgrader: &httpapi.Upgrader{},
	})
	srv := httptest.NewServer(handler)
	defer srv.Close()

	origin := "http://" + hostOf(srv.URL)
	newUser := func(t *testing.T) (cookie, userID string) {
		return signup(t, chatBase)
	}

	t.Run("handshake", func(t *testing.T) { runScenario1(t, srv.URL, origin, store, raw, registry, newUser) })
	t.Run("two_tabs", func(t *testing.T) { runScenario2(t, srv.URL, origin, store, raw, registry, newUser) })
	t.Run("reconnect", func(t *testing.T) { runScenario3(t, srv.URL, origin, store, raw, registry, newUser) })
	t.Run("stale_connection", func(t *testing.T) { runScenario4(t, srv.URL, origin, store, raw, registry, newUser) })
}

func TestIntegrationShutdownCleansUpOwnRecords(t *testing.T) {
	if os.Getenv("EDS_IT") == "" {
		t.Skip("set EDS_IT=1 with EDS_IT_REDIS to run the shutdown cleanup test")
	}
	redisAddr := requiredEnv(t, "EDS_IT_REDIS")
	store := redisstore.New(redisAddr)
	defer func() { _ = store.Close() }()
	raw := goredis.NewClient(&goredis.Options{Addr: redisAddr, ContextTimeoutEnabled: true})
	defer func() { _ = raw.Close() }()

	ctx := context.Background()

	userID := "shutdown-" + itHex(8)
	foreignID := "foreign-" + itHex(8)
	if err := store.Register(ctx, foreignID, userID, "eds-2"); err != nil {
		t.Fatalf("seed foreign record: %v", err)
	}

	defer func() {
		if err := store.Delete(ctx, foreignID); err != nil {
			t.Errorf("clean foreign fixture: %v", err)
		}
	}()
	registry := session.NewRegistry(store, "eds-1")
	defer registry.Close(ctx)
	own := make([]string, 0, 2)
	for i := 0; i < 2; i++ {
		s := &session.Session{UserID: userID, Socket: &shutdownSocket{}}
		if err := registry.Register(ctx, s); err != nil {
			t.Fatalf("register %d: %v", i, err)
		}
		own = append(own, s.ID)
	}
	t.Logf("shutdown pre (own=%v foreign=%s)", own, foreignID)

	registry.Close(ctx)

	if got := registry.Count(); got != 0 {
		t.Fatalf("registry must be empty after Close, has %d", got)
	}
	for _, id := range own {
		if _, found, err := store.Get(ctx, id); err != nil {
			t.Fatalf("get %q: %v", id, err)
		} else if found {
			t.Fatalf("own record %q must be gone after shutdown cleanup", id)
		}
	}
	if _, found, err := store.Get(ctx, foreignID); err != nil {
		t.Fatalf("get foreign: %v", err)
	} else if !found {
		t.Fatalf("foreign-owner record must survive shutdown cleanup")
	}
	waitRawUserSet(t, raw, userID, []string{foreignID})
	t.Logf("shutdown post (own records gone, foreign %s kept, raw-set=[%s])", foreignID, foreignID)
}

type shutdownSocket struct{}

func TestIntegrationDeletePreservesRecordOnIndexError(t *testing.T) {
	if os.Getenv("EDS_IT") == "" {
		t.Skip("requires test Redis")
	}
	addr := requiredEnv(t, "EDS_IT_REDIS")
	store := redisstore.New(addr)
	defer func() { _ = store.Close() }()
	raw := goredis.NewClient(&goredis.Options{Addr: addr})
	defer func() { _ = raw.Close() }()
	ctx := t.Context()
	userID, id := itHex(12), itHex(12)
	index := "eds:user:" + userID
	defer func() { _ = raw.Del(context.Background(), index, "eds:conn:"+id).Err() }()
	if err := store.Register(ctx, id, userID, "eds-1"); err != nil {
		t.Fatal(err)
	}
	if err := raw.Set(ctx, index, "invalid index type", 0).Err(); err != nil {
		t.Fatal(err)
	}
	if err := store.Delete(ctx, id); err == nil {
		t.Fatal("cleanup reported success while the index could not be updated")
	}
	if _, found, err := store.Get(ctx, id); err != nil || !found {
		t.Fatalf("record required for retry: found=%t err=%v", found, err)
	}
	if err := raw.Del(ctx, index).Err(); err != nil {
		t.Fatal(err)
	}
	if err := store.Delete(ctx, id); err != nil {
		t.Fatal(err)
	}
	if _, found, err := store.Get(ctx, id); err != nil || found {
		t.Fatalf("after retry: found=%t err=%v", found, err)
	}
}

func (shutdownSocket) WriteMessage(context.Context, []byte) error { return nil }
func (shutdownSocket) ReadMessage(context.Context) error          { return nil }
func (shutdownSocket) Close() error                               { return nil }

func startRealChatServer(t *testing.T, srcDir, dbURL string) (string, func()) {
	t.Helper()

	binName := filepath.Join(t.TempDir(), "chat-server")
	build := exec.Command("go", "build", "-o", binName, "./cmd/server")
	build.Dir = srcDir
	build.Env = append(os.Environ(), "CGO_ENABLED=0")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build chat-server: %v\n%s", err, out)
	}

	addr := "127.0.0.1:" + freePort(t)
	cmd := exec.Command(binName)
	cmd.Env = append(os.Environ(),
		"ADDR="+addr,
		"DATABASE_URL="+dbURL,
		"MIGRATIONS="+filepath.Join(srcDir, "migrations"),
	)

	if err := cmd.Start(); err != nil {
		t.Fatalf("start chat-server: %v", err)
	}

	base := "http://" + addr
	if !waitForHTTP(t, base+"/me", 15*time.Second) {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		t.Fatalf("chat-server did not become ready at %s", base)
	}

	return base, func() {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	}
}

func signup(t *testing.T, base string) (string, string) {
	t.Helper()

	body := fmt.Sprintf(`{"email":"%s@example.test","password":"hunter2hunter2","nickname":"%s"}`,
		itHex(6), itHex(6))

	resp, err := http.Post(base+"/signup", "application/json", strings.NewReader(body))
	if err != nil {
		t.Fatalf("signup: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("signup status = %d, want 201", resp.StatusCode)
	}

	var payload struct {
		UserID string `json:"user_id"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		t.Fatalf("decode signup: %v", err)
	}

	var cookie string
	for _, c := range resp.Cookies() {
		if c.Name == "session" {
			cookie = c.Value
		}
	}
	if cookie == "" {
		t.Fatal("signup did not return a session cookie")
	}
	if payload.UserID == "" {
		t.Fatal("signup did not return a user_id")
	}
	return cookie, payload.UserID
}

func runScenario1(t *testing.T, baseURL, origin string, store *redisstore.Store, raw *goredis.Client, registry *session.Registry, newUser func(*testing.T) (string, string)) {
	t.Helper()
	cookie, userID := newUser(t)
	ctx := context.Background()

	if before := recordIDs(mustLookup(ctx, store, userID)); len(before) != 0 {
		t.Fatalf("precondition: redis has %d records for user, want 0", len(before))
	}
	if got := rawUserSet(ctx, raw, userID); len(got) != 0 {
		t.Fatalf("precondition: raw user set has %v, want empty", sortedKeys(got))
	}
	dumpTransition(t, ctx, store, raw, userID, "s1 pre (no records for user)")

	deadAuth, err := chat.New("http://127.0.0.1:1", "session")
	if err != nil {
		t.Fatalf("dead chat client: %v", err)
	}
	deadSrv := httptest.NewServer(httpapi.New(httpapi.Deps{
		Auth:     app.New(deadAuth),
		Registry: registry,
		Upgrader: &httpapi.Upgrader{},
	}))
	defer deadSrv.Close()

	for _, tc := range []struct {
		name    string
		baseURL string
		origin  string
		cookie  string
	}{
		{name: "missing cookie", baseURL: baseURL, origin: origin, cookie: ""},
		{name: "bogus cookie", baseURL: baseURL, origin: origin, cookie: "bogus-token"},
		{name: "foreign origin", baseURL: baseURL, origin: "http://evil.example.com", cookie: cookie},
		{name: "chat server down", baseURL: deadSrv.URL, origin: "http://" + hostOf(deadSrv.URL), cookie: cookie},
	} {
		code, err := wsStatus(tc.baseURL, tc.origin, tc.cookie)
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		if code != http.StatusUnauthorized {
			t.Fatalf("%s status = %d, want 401", tc.name, code)
		}
		if got := registry.Count(); got != 0 {
			t.Fatalf("%s: rejection must not open a local socket, EDS memory has %d", tc.name, got)
		}
		if after := recordIDs(mustLookup(ctx, store, userID)); len(after) != 0 {
			t.Fatalf("%s: rejection must not register anything, redis has %d records", tc.name, len(after))
		}
		if got := rawUserSet(ctx, raw, userID); len(got) != 0 {
			t.Fatalf("%s: rejection must not index anything, raw user set = %v", tc.name, sortedKeys(got))
		}
	}

	dumpTransition(t, ctx, store, raw, userID, "s1 post (still no records: 401 before upgrade, EDS memory empty)")
}

func runScenario2(t *testing.T, baseURL, origin string, store *redisstore.Store, raw *goredis.Client, registry *session.Registry, newUser func(*testing.T) (string, string)) {
	t.Helper()
	cookie, userID := newUser(t)
	ctx := context.Background()

	before := idSet(ctx, store, userID)

	ws1 := openWS(t, baseURL, origin, cookie)
	after1 := waitForNew(t, ctx, store, userID, before)
	if len(after1) != 1 {
		t.Fatalf("first tab registered %d new ids, want 1", len(after1))
	}

	ws2 := openWS(t, baseURL, origin, cookie)
	after2 := waitForNew(t, ctx, store, userID, after1)
	if len(after2) != 1 {
		t.Fatalf("second tab registered %d new ids, want 1", len(after2))
	}

	got := idSet(ctx, store, userID)
	if len(got) != 2 {
		t.Fatalf("two tabs must register 2 ids, got %d", len(got))
	}
	if anyID(after1) == anyID(after2) {
		t.Fatalf("two tabs must get distinct ids, got %q", anyID(after1))
	}
	if _, ok := got[anyID(after1)]; !ok {
		t.Fatalf("first tab id must be queryable by user, got %v", got)
	}
	if _, ok := got[anyID(after2)]; !ok {
		t.Fatalf("second tab id must be queryable by user, got %v", got)
	}
	otherCookie, otherUser := newUser(t)
	other := openWS(t, baseURL, origin, otherCookie)
	otherIDs := waitForNew(t, ctx, store, otherUser, nil)
	if len(otherIDs) != 1 || got[anyID(otherIDs)] {
		t.Fatalf("second user has %v, first user's IDs are %v", otherIDs, got)
	}
	if ids := idSet(ctx, store, userID); len(ids) != 2 || !ids[anyID(after1)] || !ids[anyID(after2)] {
		t.Fatalf("first user's lookup changed after second user connected: %v", ids)
	}
	_ = other.Close()
	waitRawUserSet(t, raw, otherUser, nil)
	dumpTransition(t, ctx, store, raw, userID, "s2 two tabs (two distinct ids, both queryable by user)")
	_ = ws1.Close()
	first, second := anyID(after1), anyID(after2)
	waitRawUserSet(t, raw, userID, []string{second})
	if _, found := registry.LookupLocal(first); found {
		t.Fatalf("closed tab %q remains in EDS memory", first)
	}
	if err := registry.Send(ctx, second, []byte("still connected")); err != nil {
		t.Fatal(err)
	}
	if err := ws2.SetReadDeadline(time.Now().Add(3 * time.Second)); err != nil {
		t.Fatal(err)
	}
	if _, msg, err := ws2.ReadMessage(); err != nil || string(msg) != "still connected" {
		t.Fatalf("surviving tab received %q, error %v", msg, err)
	}
	_ = ws2.Close()
	waitRawUserSet(t, raw, userID, nil)
	if _, found := registry.LookupLocal(second); found {
		t.Fatalf("last tab %q remains in EDS memory", second)
	}
}

func runScenario3(t *testing.T, baseURL, origin string, store *redisstore.Store, raw *goredis.Client, registry *session.Registry, newUser func(*testing.T) (string, string)) {
	t.Helper()
	cookie, userID := newUser(t)
	ctx := context.Background()

	other := openWS(t, baseURL, origin, cookie)
	otherSet := waitForNew(t, ctx, store, userID, map[string]bool{})
	otherID := anyID(otherSet)

	prevSock := &blockedSocket{release: make(chan struct{})}
	releaseRead := sync.OnceFunc(func() { close(prevSock.release) })
	t.Cleanup(releaseRead)
	prevID := "prev-" + itHex(8)
	prev := &session.Session{ID: prevID, UserID: userID, Socket: prevSock}
	if err := registry.Register(ctx, prev); err != nil {
		t.Fatalf("register previous connection: %v", err)
	}
	prevDone := make(chan struct{})
	go func() {
		registry.Serve(ctx, prev)
		close(prevDone)
	}()
	dumpTransition(t, ctx, store, raw, userID, "s3 previous connection registered (prev id present, its cleanup still pending)")

	alice := openWS(t, baseURL, origin, cookie)
	aliceSet := waitForNew(t, ctx, store, userID, map[string]bool{otherID: true, prevID: true})
	aliceID := anyID(aliceSet)

	_ = alice.Close()
	waitGone(t, ctx, store, userID, aliceID)
	if err := registry.Cleanup(ctx, aliceID); err != nil {
		t.Fatalf("repeated cleanup of a closed id must be a no-op, got %v", err)
	}
	ids := recordIDs(mustLookup(ctx, store, userID))
	if !contains(ids, otherID) || !contains(ids, prevID) {
		t.Fatalf("close must remove only the closed id, got %v", ids)
	}
	dumpTransition(t, ctx, store, raw, userID, "s3 after close and repeated cleanup (alice gone, prev+other kept)")

	reconnect := openWS(t, baseURL, origin, cookie)
	reconnectSet := waitForNew(t, ctx, store, userID, map[string]bool{otherID: true, prevID: true})
	reconnectID := anyID(reconnectSet)
	if reconnectID == aliceID {
		t.Fatalf("reconnect must get a fresh id, got the closed id %q", reconnectID)
	}
	dumpTransition(t, ctx, store, raw, userID, "s3 after reconnect (fresh id issued, prev cleanup still pending)")

	releaseRead()
	select {
	case <-prevDone:
	case <-time.After(5 * time.Second):
		t.Fatal("previous-connection cleanup did not run after its delayed read end")
	}
	waitGone(t, ctx, store, userID, prevID)

	aliveIDs := recordIDs(mustLookup(ctx, store, userID))
	if !contains(aliveIDs, otherID) {
		t.Fatalf("delayed cleanup must not remove the other tab, got %v", aliveIDs)
	}
	if !contains(aliveIDs, reconnectID) {
		t.Fatalf("delayed cleanup must not remove the reconnected socket, got %v", aliveIDs)
	}
	if contains(aliveIDs, prevID) || contains(aliveIDs, aliceID) {
		t.Fatalf("closed and stale ids must be gone, got %v", aliveIDs)
	}
	waitRawUserSet(t, raw, userID, []string{otherID, reconnectID})
	dumpTransition(t, ctx, store, raw, userID, "s3 after delayed cleanup (prev+alice gone, reconnect+other kept)")

	if err := registry.Send(ctx, reconnectID, []byte("survivor-ping")); err != nil {
		t.Fatalf("delivery to the reconnected socket: %v", err)
	}
	if msg := readMessage(t, reconnect); msg != "survivor-ping" {
		t.Fatalf("reconnected socket received %q, want survivor-ping", msg)
	}
	if err := registry.Send(ctx, otherID, []byte("tab-ping")); err != nil {
		t.Fatalf("delivery to the other tab: %v", err)
	}
	if msg := readMessage(t, other); msg != "tab-ping" {
		t.Fatalf("other tab received %q, want tab-ping", msg)
	}
	_ = other.Close()
	_ = reconnect.Close()
}

type blockedSocket struct {
	release chan struct{}
}

var errSocketReleased = errors.New("ws-it: socket released")

func (s *blockedSocket) WriteMessage(context.Context, []byte) error {
	return errSocketReleased
}

func (s *blockedSocket) ReadMessage(context.Context) error {
	<-s.release
	return errSocketReleased
}

func (s *blockedSocket) Close() error {
	return nil
}

func runScenario4(t *testing.T, baseURL, origin string, store *redisstore.Store, raw *goredis.Client, registry *session.Registry, newUser func(*testing.T) (string, string)) {
	t.Helper()
	cookie, userID := newUser(t)
	ctx := context.Background()

	before := idSet(ctx, store, userID)

	alive := openWS(t, baseURL, origin, cookie)
	aliveSet := waitForNew(t, ctx, store, userID, before)
	aliveID := anyID(aliveSet)

	alienID := itHex(8)
	if err := store.Register(ctx, alienID, userID, "eds-2"); err != nil {
		t.Fatalf("seed foreign record: %v", err)
	}
	t.Cleanup(func() {
		if err := store.Delete(ctx, alienID); err != nil {
			t.Errorf("clean foreign fixture: %v", err)
		}
	})
	staleID := itHex(8)
	if err := store.Register(ctx, staleID, userID, "eds-1"); err != nil {
		t.Fatalf("seed stale record: %v", err)
	}
	t.Cleanup(func() {
		if err := store.Delete(ctx, staleID); err != nil {
			t.Errorf("clean stale fixture: %v", err)
		}
	})
	dumpTransition(t, ctx, store, raw, userID, "s4 seeded (alive=eds-1 local, stale=eds-1 absent locally, foreign=eds-2)")

	if err := registry.Send(ctx, staleID, []byte("hello")); err == nil {
		t.Fatal("send to a socket absent from owner memory must fail")
	}
	if err := registry.Send(ctx, staleID, []byte("again")); err == nil {
		t.Fatal("repeated stale send must fail")
	}
	waitRawUserSet(t, raw, userID, []string{aliveID, alienID})
	dumpTransition(t, ctx, store, raw, userID, "s4 after stale send (stale removed once, alive+foreign kept)")

	afterIDs := recordIDs(mustLookup(ctx, store, userID))
	if !contains(afterIDs, aliveID) {
		t.Fatalf("live socket must be preserved, got %v", afterIDs)
	}
	if !contains(afterIDs, alienID) {
		t.Fatalf("foreign-owner record must be preserved, got %v", afterIDs)
	}
	if contains(afterIDs, staleID) {
		t.Fatalf("stale record must be deleted, got %v", afterIDs)
	}
	_ = alive.Close()
	waitRawUserSet(t, raw, userID, []string{alienID})
}

func wsStatus(baseURL, origin, cookie string) (int, error) {
	dialer := websocket.Dialer{HandshakeTimeout: 3 * time.Second}
	header := http.Header{}
	if origin != "" {
		header.Set("Origin", origin)
	}
	if cookie != "" {
		header.Set("Cookie", "session="+cookie)
	}
	conn, resp, err := dialer.Dial(wsURL(baseURL), header)
	if err != nil {
		if resp != nil {
			_ = resp.Body.Close()
			return resp.StatusCode, nil
		}
		return 0, err
	}
	_ = conn.Close()
	return 0, nil
}

func openWS(t *testing.T, baseURL, origin, cookie string) *websocket.Conn {
	t.Helper()
	dialer := websocket.Dialer{HandshakeTimeout: 3 * time.Second}
	header := http.Header{}
	header.Set("Origin", origin)
	header.Set("Cookie", "session="+cookie)
	conn, resp, err := dialer.Dial(wsURL(baseURL), header)
	if err != nil {
		if resp != nil {
			t.Fatalf("dial ws: status %d: %v", resp.StatusCode, err)
		}
		t.Fatalf("dial ws: %v", err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	return conn
}

func readMessage(t *testing.T, c *websocket.Conn) string {
	t.Helper()
	if err := c.SetReadDeadline(time.Now().Add(3 * time.Second)); err != nil {
		t.Fatalf("set read deadline: %v", err)
	}
	_, data, err := c.ReadMessage()
	if err != nil {
		t.Fatalf("read message: %v", err)
	}
	return string(data)
}

func wsURL(baseURL string) string {
	u := strings.TrimPrefix(baseURL, "http://")
	return "ws://" + u + "/ws"
}

func hostOf(urlStr string) string {
	host := strings.TrimPrefix(strings.TrimPrefix(urlStr, "http://"), "https://")
	if i := strings.IndexByte(host, '/'); i >= 0 {
		host = host[:i]
	}
	return host
}

func mustLookup(ctx context.Context, store *redisstore.Store, userID string) []session.Record {
	recs, err := store.Lookup(ctx, userID)
	if err != nil {
		panic(err)
	}
	return recs
}

func idSet(ctx context.Context, store *redisstore.Store, userID string) map[string]bool {
	seen := map[string]bool{}
	for _, r := range mustLookup(ctx, store, userID) {
		seen[r.ConnectionID] = true
	}
	return seen
}

const rawUserKeyPrefix = "eds:user:"

func rawUserSet(ctx context.Context, raw *goredis.Client, userID string) map[string]bool {
	members, err := raw.SMembers(ctx, rawUserKeyPrefix+userID).Result()
	if err != nil {
		panic(err)
	}
	out := make(map[string]bool, len(members))
	for _, m := range members {
		out[m] = true
	}
	return out
}

func sortedKeys(set map[string]bool) []string {
	out := make([]string, 0, len(set))
	for k := range set {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func dumpTransition(t *testing.T, ctx context.Context, store *redisstore.Store, raw *goredis.Client, userID, phase string) {
	t.Helper()
	t.Logf("[%s] redis user=%s resolved=%v raw-set=%v", phase, userID, recordIDs(mustLookup(ctx, store, userID)), sortedKeys(rawUserSet(ctx, raw, userID)))
}

func waitRawUserSet(t *testing.T, raw *goredis.Client, userID string, want []string) {
	t.Helper()
	ctx := context.Background()
	wantSet := make(map[string]bool, len(want))
	for _, id := range want {
		wantSet[id] = true
	}
	deadline := time.After(5 * time.Second)
	for {
		got := rawUserSet(ctx, raw, userID)
		if len(got) == len(wantSet) {
			match := true
			for id := range got {
				if !wantSet[id] {
					match = false
					break
				}
			}
			if match {
				return
			}
		}
		select {
		case <-deadline:
			t.Fatalf("raw user set for %s = %v, want %v", userID, sortedKeys(got), want)
		case <-time.After(10 * time.Millisecond):
		}
	}
}

func waitForNew(t *testing.T, ctx context.Context, store *redisstore.Store, userID string, before map[string]bool) map[string]bool {
	t.Helper()
	deadline := time.After(5 * time.Second)
	for {
		seen := idSet(ctx, store, userID)
		var fresh []string
		for id := range seen {
			if !before[id] {
				fresh = append(fresh, id)
			}
		}
		if len(fresh) >= 1 {
			out := map[string]bool{}
			for _, id := range fresh {
				out[id] = true
			}
			return out
		}
		select {
		case <-deadline:
			t.Fatalf("timed out waiting for a new id, ids=%v", recordIDs(mustLookup(ctx, store, userID)))
			return nil
		case <-time.After(10 * time.Millisecond):
		}
	}
}

func anyID(set map[string]bool) string {
	for id := range set {
		return id
	}
	return ""
}

func waitGone(t *testing.T, ctx context.Context, store *redisstore.Store, userID, id string) {
	t.Helper()
	deadline := time.After(5 * time.Second)
	for {
		if !contains(recordIDs(mustLookup(ctx, store, userID)), id) {
			return
		}
		select {
		case <-deadline:
			t.Fatalf("timed out waiting for %q to be removed", id)
		case <-time.After(10 * time.Millisecond):
		}
	}
}

func recordIDs(recs []session.Record) []string {
	ids := make([]string, 0, len(recs))
	for _, r := range recs {
		ids = append(ids, r.ConnectionID)
	}
	return ids
}

func contains(ids []string, want string) bool {
	for _, id := range ids {
		if id == want {
			return true
		}
	}
	return false
}

func waitForHTTP(t *testing.T, url string, d time.Duration) bool {
	t.Helper()
	deadline := time.Now().Add(d)
	for time.Now().Before(deadline) {
		resp, err := http.Get(url)
		if err == nil {
			_ = resp.Body.Close()
			return true
		}
		time.Sleep(50 * time.Millisecond)
	}
	return false
}

func freePort(t *testing.T) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("free port: %v", err)
	}
	defer func() { _ = l.Close() }()
	_, port, _ := net.SplitHostPort(l.Addr().String())
	return port
}
