package size

import "testing"

func TestPowersOf1000(t *testing.T) {
	for bytes, want := range map[int64]string{512: "512 bytes", 3_100_000: "3.1 MB", 24_000_000: "24 MB", 1_400_000_000: "1.4 GB", 2_000: "2 KB"} {
		if got := Text(bytes); got != want {
			t.Errorf("%d: %q, want %q", bytes, got, want)
		}
	}
	if got := Of(8_100_000, 24_000_000); got != "8.1 of 24 MB" {
		t.Errorf("Of: %q", got)
	}
}
