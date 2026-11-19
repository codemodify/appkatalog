package brand

import "testing"

// TestBaked: appkatalog's own edition bakes no brand; under the
// brandtest tag, the VM gate's test brand with its signed config and logo.
func TestBaked(t *testing.T) {
	baked := Baked()
	if testBrand {
		if baked == nil || baked.ID != "acme-test" || baked.Config == nil || Logo() == nil {
			t.Fatalf("the test brand: %+v", baked)
		}
		return
	}
	if baked != nil || Logo() != nil {
		t.Fatalf("appkatalog's own edition baked a brand: %+v", baked)
	}
}
