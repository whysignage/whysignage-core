// Package mailguard keeps SMTP budgets across process restarts. No message
// content or plaintext addresses are stored in the budget bucket.
package mailguard

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	bolt "go.etcd.io/bbolt"
)

var Limited = errors.New("mail rate limit")
var Duplicate = errors.New("duplicate mail")
var mu sync.Mutex
var nextAlert time.Time

func Alert(reason string) {
	mu.Lock()
	defer mu.Unlock()
	if time.Now().Before(nextAlert) {
		return
	}
	nextAlert = time.Now().Add(5 * time.Minute)
	slog.Warn("mailguard", "event", reason)
}
func Key(parts ...string) string {
	data, _ := json.Marshal(parts)
	return fmt.Sprintf("%x", sha256.Sum256(data))
}
func Normal(s string) string { return strings.ToLower(strings.Join(strings.Fields(s), " ")) }
func Address(s string) string {
	user, domain, ok := strings.Cut(Normal(s), "@")
	if !ok {
		return Normal(s)
	}
	user, _, _ = strings.Cut(user, "+")
	if domain == "googlemail.com" || domain == "gmail.com" {
		domain = "gmail.com"
		user = strings.ReplaceAll(user, ".", "")
	}
	return user + "@" + domain
}
func Update(fn func(*bolt.Tx) error) error {
	dir := os.Getenv("WS_MAIL_STATE")
	if dir == "" {
		dir = os.Getenv("STATE_DIRECTORY")
	}
	if dir == "" {
		base, e := os.UserConfigDir()
		if e != nil {
			return e
		}
		dir = filepath.Join(base, "whysignage", "core-mail")
	}
	if !filepath.IsAbs(dir) {
		return errors.New("mail state requires absolute path")
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	db, err := bolt.Open(filepath.Join(dir, "core-mail.db"), 0600, &bolt.Options{Timeout: 2 * time.Second})
	if err != nil {
		Alert("storage unavailable")
		return err
	}
	defer db.Close()
	return db.Update(fn)
}

type Rule struct {
	ID               string
	Burst, Hour, Day int
	Gap              int64
}

func Budget(id string, burst, hour, day int) Rule { return Rule{id, burst, hour, day, 0} }
func Once(key string, seconds int64) Rule         { return Rule{ID: key, Gap: seconds} }
func Check(tx *bolt.Tx, now int64, rules ...Rule) error {
	b, e := tx.CreateBucketIfNotExists([]byte("limits"))
	if e != nil {
		return e
	}
	// Sweep at most hourly. Every counter has a bounded retention.
	var swept int64
	if v := b.Get([]byte("sweep")); v != nil {
		if err := json.Unmarshal(v, &swept); err != nil {
			return err
		}
	}
	if now-swept >= 3600 {
		c := b.Cursor()
		for k, v := c.First(); k != nil; k, v = c.Next() {
			if string(k) == "sweep" {
				continue
			}
			var hits []int64
			if err := json.Unmarshal(v, &hits); err != nil {
				return err
			}
			if len(hits) == 0 || hits[len(hits)-1] <= now-86400 {
				if err := c.Delete(); err != nil {
					return err
				}
			}
		}
		data, _ := json.Marshal(now)
		if err := b.Put([]byte("sweep"), data); err != nil {
			return err
		}
	}
	for _, r := range rules {
		key := []byte(Key(r.ID))
		var hits []int64
		if v := b.Get(key); v != nil {
			if err := json.Unmarshal(v, &hits); err != nil {
				return err
			}
		}
		keep := hits[:0]
		minute, hour := 0, 0
		for _, ts := range hits {
			if r.Gap > 0 {
				if ts > now-r.Gap {
					return Duplicate
				}
				continue
			}
			if ts > now-86400 {
				keep = append(keep, ts)
			}
			if ts > now-3600 {
				hour++
			}
			if ts > now-60 {
				minute++
			}
		}
		if r.Gap == 0 && (minute >= r.Burst || hour >= r.Hour || len(keep) >= r.Day) {
			Alert("budget or burst paused")
			return Limited
		}
		data, _ := json.Marshal(append(keep, now))
		if err := b.Put(key, data); err != nil {
			return err
		}
	}
	return nil
}
func Reserve(rules ...Rule) error {
	return Update(func(tx *bolt.Tx) error { return Check(tx, time.Now().Unix(), rules...) })
}
func Delivery(channel string, to []string, subject, body string) error {
	rules := []Rule{}
	seen := map[string]bool{}
	for _, addr := range to {
		id := Address(addr)
		if seen[id] {
			continue
		}
		seen[id] = true
		rules = append(rules, Budget(channel+"/to/"+id, 5, 20, 80), Once(Key(channel, id, Normal(subject), Normal(body)), 120))
	}
	if len(seen) > 50 {
		return Limited
	}
	rules = append(rules, Budget(channel+"/all", 50, 500, 3000))
	return Reserve(rules...)
}
