package host

import (
	"strings"
	"testing"
	"time"
)

func TestHTTPBufferedAnswerDoesNotInventGenerationSpeed(t *testing.T) {
	stream := "data: {\"type\":\"response.output_text.delta\",\"delta\":\"one\"}\n\ndata: {\"type\":\"response.output_text.delta\",\"delta\":\"two\"}\n\ndata: {\"type\":\"response.completed\",\"response\":{\"status\":\"completed\",\"usage\":{\"output_tokens\":2}}}\n\n"
	r, err := ReadHTTPStream(strings.NewReader(stream), time.Now())
	if err != nil || r.Text != "onetwo" || r.FirstTokenMS == nil || r.TokensPerSecond != nil || r.GenerationMS != nil {
		t.Fatalf("buffering misrepresented: %+v, %v", r, err)
	}
}
