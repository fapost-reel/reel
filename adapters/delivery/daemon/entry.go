package daemon

import (
	"crypto/rand"
	"sync"
	"time"
)

// codeLife is long enough for a browser to start and short enough that a link left in a history is
// worth nothing.
const codeLife = 30 * time.Second

// codes are the one-time codes that wait to be used. A code goes in an address, which a browser
// keeps, so it is not the token and works once.
type codes struct {
	now func() time.Time

	mu    sync.Mutex
	until map[string]time.Time
}

func newCodes(now func() time.Time) *codes {
	return &codes{now: now, until: map[string]time.Time{}}
}

func (c *codes) issue() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	now := c.now()
	for code, until := range c.until {
		if !now.Before(until) {
			delete(c.until, code)
		}
	}
	code := rand.Text()
	c.until[code] = now.Add(codeLife)
	return code
}

// redeem uses a code up and reports whether it was still good.
func (c *codes) redeem(code string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	until, ok := c.until[code]
	delete(c.until, code)
	return ok && c.now().Before(until)
}
