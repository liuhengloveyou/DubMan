package export

import (
	"strings"
	"testing"
	"time"
)

func TestPreviewArgsUseExplicitDuration(t *testing.T) {
	args := previewArgs(int64(90 * time.Second))
	joined := strings.Join(args, " ")
	if strings.Contains(joined, "-shortest") {
		t.Fatalf("preview must not use -shortest: %s", joined)
	}
	if !strings.Contains(joined, "-t 90.000000") {
		t.Fatalf("preview must pass explicit duration: %s", joined)
	}
	if !strings.Contains(joined, "-af apad") {
		t.Fatalf("preview must pad short audio: %s", joined)
	}
	if !strings.Contains(joined, "-c:v copy") {
		t.Fatalf("preview must stream-copy video: %s", joined)
	}
}
