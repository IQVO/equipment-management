package usecases

import (
	"context"
	"errors"
	"slices"
	"testing"
)

type counted struct{ got []string }

func (c *counted) SignOn(_ context.Context, o, r string) { c.got = append(c.got, "signon:"+o+"/"+r) }
func (c *counted) Inspection(_ context.Context, o, r string) {
	c.got = append(c.got, "inspection:"+o+"/"+r)
}

func TestCommandsAreCountedByOutcomeAndBoundedReason(t *testing.T) {
	c := &counted{}
	s := NewService(Deps{Metrics: c})
	ctx := context.Background()
	_, _ = s.SignOn(ctx, SignOnInput{})
	_, _ = s.SubmitInspection(ctx, SubmitInspectionInput{Site: "S1", UnitCode: "U1"})
	s.countSignOn(ctx, true, nil)
	s.countSignOn(ctx, false, nil)
	s.countSignOn(ctx, false, errors.New("boom"))
	s.countInspection(ctx, "FAIL", nil)
	s.countInspection(ctx, "PASS", nil)
	want := []string{
		"signon:rejected/invalid-associate-id", "inspection:rejected/invalid-associate-id", "signon:accepted/",
		"signon:unchanged/", "signon:error/", "inspection:fail/", "inspection:pass/",
	}
	if !slices.Equal(c.got, want) {
		t.Fatalf("counted %q, want %q", c.got, want)
	}
}
