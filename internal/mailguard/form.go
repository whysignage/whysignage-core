package mailguard

import (
	"crypto/rand"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"sync"
	"time"
)

type Form struct {
	Trap    string `json:"homepage,omitempty"`
	Elapsed *int64 `json:"elapsed_ms,omitempty"`
	Answer  string `json:"answer,omitempty"`
}
type attempt struct {
	start  time.Time
	count  int
	answer string
	until  time.Time
}

type Gate struct {
	sync.Mutex
	items map[string]attempt
}

// Per-source friction is supplementary. The persistent recipient quotas
// still apply even when a client omits or fabricates its timing.
func (f Form) Allow(forms *Gate, w http.ResponseWriter, channel, ip string) bool {
	if f.Trap != "" {
		Alert("trap")
		http.Error(w, "invalid form", 400)
		return false
	}
	id := Key(channel, ip)
	forms.Lock()
	if forms.items == nil {
		forms.items = make(map[string]attempt)
	}
	now := time.Now()
	a := forms.items[id]
	if now.Sub(a.start) >= 10*time.Minute {
		a = attempt{start: now}
	}
	if len(forms.items) >= 10000 {
		for k, v := range forms.items {
			if now.Sub(v.start) >= 10*time.Minute {
				delete(forms.items, k)
			}
		}
		if len(forms.items) >= 10000 && a.count == 0 {
			forms.Unlock()
			w.WriteHeader(429)
			return false
		}
	}
	a.count++
	solved := a.answer != "" && now.Before(a.until) && a.answer == f.Answer
	a.answer = ""
	need := !solved && (a.count > 2 || f.Elapsed != nil && *f.Elapsed < 1100)
	var question string
	if need {
		var b [2]byte
		rand.Read(b[:])
		x, y := int(b[0])+10, int(b[1])+10
		question = fmt.Sprintf("%d + %d = ?", x, y)
		a.answer = strconv.Itoa(x + y)
		a.until = now.Add(2 * time.Minute)
	}
	forms.items[id] = a
	forms.Unlock()
	if need {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(428)
		_ = json.NewEncoder(w).Encode(map[string]string{"challenge": question})
		return false
	}
	return true
}
func Auth(channel, ip, email string) error {
	return Reserve(Budget(channel+"/addr/"+Address(email), 1, 4, 10), Budget(channel+"/ip/"+ip, 6, 30, 90), Budget(channel+"/global", 40, 400, 2000))
}
