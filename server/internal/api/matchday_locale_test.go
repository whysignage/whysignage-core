package api

import (
	"bytes"
	"testing"
)

func TestMatchdayPresentationPreservesOtherWidgets(t *testing.T) {
	raw := []byte("<script>const event='Casa'</script>")
	if !bytes.Equal(matchdayPresentation(raw), raw) {
		t.Fatal("unexpected script injection")
	}
}
