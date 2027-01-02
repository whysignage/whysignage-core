package mailguard

import (
	"encoding/json"
	"fmt"
	bolt "go.etcd.io/bbolt"
	"net/http/httptest"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
)

func TestQuota(t *testing.T) {
	t.Setenv("WS_MAIL_STATE", t.TempDir())
	var success atomic.Int32
	var wg sync.WaitGroup
	for i := range 10 {
		wg.Go(func() {
			if err := Auth("reset", strconv.Itoa(i), fmt.Sprintf("a.b+%d@gmail.com", i)); err == nil {
				success.Add(1)
			} else if err != Limited {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if success.Load() != 1 {
		t.Fatal(success.Load())
	}
	if err := Auth("register", "ip", "ab@gmail.com"); err != nil {
		t.Fatal(err)
	}
	check := func(now int64) error {
		return Update(func(tx *bolt.Tx) error { return Check(tx, now, Budget("window", 1, 2, 3)) })
	}
	for _, tc := range []struct {
		n    int64
		want error
	}{{0, nil}, {59, Limited}, {60, nil}, {120, Limited}, {3600, nil}, {7200, Limited}, {86400, nil}} {
		if got := check(tc.n); got != tc.want {
			t.Fatal(tc, got)
		}
	}
}
func TestChallenge(t *testing.T) {
	var gate Gate
	id := t.TempDir()
	n := int64(10)
	f := Form{Elapsed: &n}
	w := httptest.NewRecorder()
	if f.Allow(&gate, w, id, "ip") || w.Code != 428 {
		t.Fatal(w.Code)
	}
	var data map[string]string
	json.Unmarshal(w.Body.Bytes(), &data)
	var a, b int
	if _, e := fmt.Sscanf(data["challenge"], "%d + %d = ?", &a, &b); e != nil {
		t.Fatal(e)
	}
	f.Answer = strconv.Itoa(a + b)
	if !f.Allow(&gate, httptest.NewRecorder(), id, "ip") || f.Allow(&gate, httptest.NewRecorder(), id, "ip") {
		t.Fatal("answer replay")
	}
	if (Form{Trap: "bot"}).Allow(&gate, httptest.NewRecorder(), id, "ip") {
		t.Fatal("trap")
	}
}
