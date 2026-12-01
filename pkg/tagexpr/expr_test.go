package tagexpr

import "testing"

func TestParseAndEval(t *testing.T) {
	tests := []struct {
		name string
		expr string
		tags []string
		want bool
	}{
		{
			name: "simple match case insensitive",
			expr: "Location:Milano",
			tags: []string{"location:milano", "floor:1"},
			want: true,
		},
		{
			name: "and + not precedence",
			expr: "promo && !zone:magazzino",
			tags: []string{"promo", "retail"},
			want: true,
		},
		{
			name: "and + not excluded",
			expr: "promo AND NOT zone:magazzino",
			tags: []string{"promo", "zone:magazzino"},
			want: false,
		},
		{
			name: "precedence not > and > or",
			expr: "vip || promo AND NOT archived",
			tags: []string{"vip", "archived"},
			want: true,
		},
		{
			name: "parentheses override precedence",
			expr: "(location:milano OR location:roma) && !status:manutenzione",
			tags: []string{"location:roma", "retail"},
			want: true,
		},
		{
			name: "double negation and quoted tag",
			expr: `!!"summer sale" && hd/4k`,
			tags: []string{"summer sale", "hd/4k"},
			want: true,
		},
		{
			name: "unicode dash and colon tags",
			expr: "store-01:front && !offline",
			tags: []string{"store-01:front"},
			want: true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := Matches(tc.expr, tc.tags)
			if err != nil {
				t.Fatalf("unexpected parse error for %q: %v", tc.expr, err)
			}
			if got != tc.want {
				t.Fatalf("Matches(%q, %v) = %v, want %v", tc.expr, tc.tags, got, tc.want)
			}
		})
	}
}

func TestParseErrors(t *testing.T) {
	bad := []string{
		"",
		"   ",
		"AND promo",
		"promo AND",
		"(promo OR retail",
		"promo)",
		`"unterminated`,
		"promo retail",
	}
	for _, expr := range bad {
		if _, err := Parse(expr); err == nil {
			t.Errorf("expected Parse(%q) to fail, got nil", expr)
		}
	}
	if err := Validate("   "); err != nil {
		t.Fatalf("Validate empty should succeed, got %v", err)
	}
	ok, err := Matches("", []string{"anything"})
	if err != nil || !ok {
		t.Fatalf("Matches empty should return true, got ok=%v err=%v", ok, err)
	}
}

func TestNormalizeTags(t *testing.T) {
	got := NormalizeTags([]string{"  Promo ", "promo", "", "Location:Milano", "location:milano"})
	if len(got) != 2 || got[0] != "Promo" || got[1] != "Location:Milano" {
		t.Fatalf("unexpected normalized tags: %#v", got)
	}
}
