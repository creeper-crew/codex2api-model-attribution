package host

import (
	"io"
	"time"

	"github.com/creeper-crew/codex2api-model-attribution/internal/detector"
)

// ReadHTTPStream uses the same evidence and timing rules as the native CPA host.
// Multiple deltas received in one network read form one observation, so a fully
// buffered answer never acquires an invented generation speed.
func ReadHTTPStream(body io.Reader, started time.Time) (reply detector.Reply, err error) {
	p := streamParser{}
	timing := responseTiming{started: started}
	defer func() { timing.apply(&reply, time.Now()) }()
	buf := make([]byte, 32<<10)
	for {
		n, readErr := body.Read(buf)
		at := time.Now()
		if n > 0 {
			before := p.text.Len()
			if err = p.feed(buf[:n]); err != nil {
				return p.snapshot(), err
			}
			timing.observe(p.text.Len() > before, at)
		}
		if readErr != nil {
			if readErr != io.EOF {
				return p.snapshot(), readErr
			}
			return p.reply()
		}
	}
}
