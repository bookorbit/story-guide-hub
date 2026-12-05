package isbn

import "testing"

func TestNormalize(t *testing.T) {
	cases := map[string]string{
		"9780140439083":     "9780140439083",
		"978-0-14-043908-3": "9780140439083",
		"0140439080":        "9780140439083",
		"0-8044-2957-X":     "9780804429573",
		"080442957x":        "9780804429573",
	}
	for in, want := range cases {
		if got, ok := Normalize(in); !ok || got != want {
			t.Errorf("%s: got %q %v, want %s", in, got, ok, want)
		}
	}
	for _, bad := range []string{"9780140439084", "0140439081", "12345", "X140439080", "9770140439083", "978014043908a", ""} {
		if got, ok := Normalize(bad); ok {
			t.Errorf("%s: accepted as %s", bad, got)
		}
	}
}
