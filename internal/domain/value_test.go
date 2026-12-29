package domain

import "testing"

func TestParseMoney(t *testing.T) {
	for raw, want := range map[string]Money{
		"1": "1.00", "0010.5": "10.50", "0": "0.00", "999999999999999999.99": "999999999999999999.99",
		"-1": "", "1.234": "", "1e3": "", "": "", ".5": "", "1000000000000000000": "",
	} {
		got, ok := ParseMoney(raw)
		if got != want || ok != (want != "") {
			t.Errorf("ParseMoney(%q) = %q, %v; want %q", raw, got, ok, want)
		}
	}
	if Money("9.00").Compare("10.00") >= 0 || Money("10.01").Compare("10.00") <= 0 || Money("1.00").Compare("1.00") != 0 {
		t.Error("Compare must be numeric")
	}
}

func TestParseCompanyCode(t *testing.T) {
	code, err := ParseCompanyCode(" acme01 ")
	if err != nil || code != "ACME01" {
		t.Errorf("code = %q, %v", code, err)
	}
	for _, raw := range []string{"ABC", "ACME-01", "ABCDEFGHIJKLMNOPQ", ""} {
		_, err := ParseCompanyCode(raw)
		wantErr(t, err, errField)
	}
}
