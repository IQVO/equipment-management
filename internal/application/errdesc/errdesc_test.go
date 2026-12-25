package errdesc_test

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/claudioed/equipment-management/internal/application/errdesc"
)

type pgErr struct{ code, msg string }

func (e pgErr) Error() string    { return e.msg }
func (e pgErr) SQLState() string { return e.code }

func TestOfDropsTheTextOfEveryDatabaseError(t *testing.T) {
	a := fmt.Errorf("save: %w", pgErr{"22P02", `invalid input "secret-a"`})
	b := pgErr{"23505", `duplicate key (secret-b)`}
	got := errdesc.Of(fmt.Errorf("sweep: %w", errors.Join(a, b, errors.New("count failed"))))
	if strings.Contains(got, "secret") {
		t.Fatalf("value quoted: %q", got)
	}
	for _, want := range []string{"sweep: ", "save: ", "22P02", "23505", "count failed"} {
		if !strings.Contains(got, want) {
			t.Errorf("%q lacks %q", got, want)
		}
	}
	if errdesc.Of(nil) != "" || errdesc.Of(errors.New("plain")) != "plain" {
		t.Error("nil or plain error changed")
	}
}
