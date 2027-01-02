package words

import "testing"

func TestWords(t *testing.T) {
	cases := []struct {
		got, want string
	}{
		{Pick(1, "app", "apps"), "app"},
		{Pick(0, "app", "apps"), "apps"},
		{Count(1, "copy", "copies"), "1 copy"},
		{Count(int64(3), "copy", "copies"), "3 copies"},
		{Counted(uint64(1), "disk"), "1 disk"},
		{Counted(2, "disk"), "2 disks"},
		{Counted(0, "disk"), "0 disks"},
		{Possessive("Acme"), "Acme's"},
		{Possessive("Harris Tools"), "Harris Tools'"},
		{Grouped("999"), "999"},
		{Grouped("27866143"), "27,866,143"},
	}
	for _, c := range cases {
		if c.got != c.want {
			t.Errorf("got %q, want %q", c.got, c.want)
		}
	}
}
