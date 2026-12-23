package paging_test

import (
	"encoding/base64"
	"errors"
	"reflect"
	"strings"
	"testing"

	"pgregory.net/rapid"

	"github.com/claudioed/equipment-management/internal/application/paging"
)

func TestLimitDefaultsAndBounds(t *testing.T) {
	for _, c := range []struct {
		in      int
		want    int
		wantErr bool
	}{
		{0, paging.DefaultLimit, false},
		{1, 1, false},
		{37, 37, false},
		{paging.MaxLimit, paging.MaxLimit, false},
		{paging.MaxLimit + 1, 0, true},
		{-1, 0, true},
		{1 << 40, 0, true},
	} {
		got, err := paging.Limit(c.in)
		if c.wantErr != (err != nil) || (err != nil && !errors.Is(err, paging.ErrInvalidLimit)) || got != c.want {
			t.Errorf("Limit(%d) = %d, %v; want %d, error %v", c.in, got, err, c.want, c.wantErr)
		}
	}
	if paging.DefaultLimit != 100 || paging.MaxLimit != 500 {
		t.Fatalf("default %d max %d, want 100 and 500", paging.DefaultLimit, paging.MaxLimit)
	}
}

func TestEncodeDecodeRoundTrip(t *testing.T) {
	token := paging.Encode("RT-01")
	got, err := paging.Decode(token, 1)
	if err != nil || !reflect.DeepEqual(got, []string{"RT-01"}) {
		t.Fatalf("Decode(%q) = %v, %v", token, got, err)
	}
	two := paging.Encode("2026-12-22T08:00:00.123456789Z", "0194f3c2-7b1a-7c3e-8a5d-1234567890ab")
	got, err = paging.Decode(two, 2)
	if err != nil || len(got) != 2 || got[0] != "2026-12-22T08:00:00.123456789Z" {
		t.Fatalf("Decode(%q) = %v, %v", two, got, err)
	}
	if strings.ContainsAny(two, "=+/ ") {
		t.Fatalf("token %q is not URL safe", two)
	}
}

func TestDecodeRefusesWhatEncodeNeverMakes(t *testing.T) {
	raw := func(s string) string { return base64.RawURLEncoding.EncodeToString([]byte(s)) }
	for name, token := range map[string]string{
		"empty":               "",
		"not base64":          "***",
		"no version":          raw("a\x1fb"),
		"other version":       raw("2\x1fa\x1fb"),
		"no separator":        raw("1ab"),
		"too few parts":       paging.Encode("a"),
		"too many parts":      paging.Encode("a", "b", "c"),
		"an empty part":       raw("1\x1fa\x1f"),
		"padding is not ours": paging.Encode("a", "b") + "=",
		"whitespace":          " " + paging.Encode("a", "b"),
		"a newline":           paging.Encode("a", "b")[:2] + "\n" + paging.Encode("a", "b")[2:],
	} {
		if _, err := paging.Decode(token, 2); !errors.Is(err, paging.ErrInvalidCursor) {
			t.Errorf("%s: Decode(%q, 2) = %v, want ErrInvalidCursor", name, token, err)
		}
	}
	if _, err := paging.Decode(paging.Encode("a", "b"), 0); !errors.Is(err, paging.ErrInvalidCursor) {
		t.Errorf("Decode with no parts wanted: %v", err)
	}
}

func TestTrimKeepsAtMostLimitRowsAndSaysWhetherThereWereMore(t *testing.T) {
	rows := []int{1, 2, 3, 4, 5}
	for _, c := range []struct {
		limit int
		page  []int
		more  bool
	}{
		{5, rows, false},
		{4, rows[:4], true},
		{1, rows[:1], true},
		{6, rows, false},
	} {
		page, more := paging.Trim(rows, c.limit)
		if !reflect.DeepEqual(page, c.page) || more != c.more {
			t.Errorf("Trim(%v, %d) = %v, %v; want %v, %v", rows, c.limit, page, more, c.page, c.more)
		}
	}
	if page, more := paging.Trim([]int(nil), 3); len(page) != 0 || more {
		t.Fatalf("Trim(nil) = %v, %v", page, more)
	}
}

// Any parts a token can carry (no empty part, no separator inside) come back unchanged.
func TestPropEncodeDecodeRoundTrips(t *testing.T) {
	part := rapid.StringMatching(`[^\x00-\x1f]{1,40}`)
	rapid.Check(t, func(t *rapid.T) {
		n := rapid.IntRange(1, 4).Draw(t, "n")
		parts := make([]string, n)
		for i := range parts {
			parts[i] = part.Draw(t, "part")
		}
		got, err := paging.Decode(paging.Encode(parts...), n)
		if err != nil || !reflect.DeepEqual(got, parts) {
			t.Fatalf("Decode(Encode(%q)) = %q, %v", parts, got, err)
		}
		if _, err := paging.Decode(paging.Encode(parts...), n+1); err == nil {
			t.Fatalf("a token of %d parts was accepted as %d", n, n+1)
		}
	})
}

func TestPropTrimAgainstSlicing(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		rows := rapid.SliceOfN(rapid.Int(), 0, 20).Draw(t, "rows")
		limit := rapid.IntRange(1, 25).Draw(t, "limit")
		page, more := paging.Trim(rows, limit)
		wantMore := len(rows) > limit
		want := rows
		if wantMore {
			want = rows[:limit]
		}
		if more != wantMore || len(page) != len(want) {
			t.Fatalf("Trim(%d rows, %d) = %d rows, more %v", len(rows), limit, len(page), more)
		}
		for i := range page {
			if page[i] != want[i] {
				t.Fatalf("row %d = %d, want %d", i, page[i], want[i])
			}
		}
	})
}

func FuzzDecode(f *testing.F) {
	f.Add(paging.Encode("a", "b"), 2)
	f.Add("", 1)
	f.Add("%%%", 3)
	f.Fuzz(func(t *testing.T, token string, n int) {
		parts, err := paging.Decode(token, n)
		if err != nil {
			return
		}
		if len(parts) != n || paging.Encode(parts...) != token {
			t.Fatalf("Decode(%q, %d) = %q, which does not encode back", token, n, parts)
		}
	})
}
