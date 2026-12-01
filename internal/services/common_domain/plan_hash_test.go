package common_domain

import "testing"

func TestNormalizePlanHash(t *testing.T) {
	tests := []struct {
		in   string
		want string
	}{
		{"", ""},
		{"  0x062088e703ad6736 ", "0x062088E703AD6736"},
		{"0X062088e703ad6736", "0x062088E703AD6736"},
		{"0x062088E703AD6736", "0x062088E703AD6736"},
		{"legacy", "legacy"},
	}
	for _, tc := range tests {
		if got := NormalizePlanHash(tc.in); got != tc.want {
			t.Errorf("NormalizePlanHash(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestExtractPlanHashFromXML(t *testing.T) {
	xml := `<ShowPlanXML><BatchSequence><Batch><Statements><StmtSimple QueryHash="0x04CE09FE7C6C3860" QueryPlanHash="0x062088e703ad6736" /></Statements></Batch></BatchSequence></ShowPlanXML>`
	if got := ExtractPlanHashFromXML(xml); got != "0x062088E703AD6736" {
		t.Fatalf("ExtractPlanHashFromXML() = %q, want 0x062088E703AD6736", got)
	}
	if got := ExtractPlanHashFromXML("<ShowPlanXML />"); got != "" {
		t.Fatalf("expected empty hash, got %q", got)
	}
}
