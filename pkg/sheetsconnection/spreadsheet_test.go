package sheetsconnection

import "testing"

func TestParseSpreadsheetRef(t *testing.T) {
	const id = "1K_XhIDi0QaVGs45Wui56Vul9eqQQ1TP1"
	for _, tc := range []struct {
		input, want string
	}{
		{id, id},
		{"  " + id + "\n", id},
		{"https://docs.google.com/spreadsheets/d/" + id + "/edit?gid=1987957709#gid=1987957709", id},
		{"https://docs.google.com/spreadsheets/d/" + id, id},
		{"https://docs.google.com/spreadsheets/u/0/d/" + id + "/edit", id},
		{"docs.google.com/spreadsheets/d/" + id + "/", id},
		{"HTTPS://DOCS.GOOGLE.COM/spreadsheets/d/" + id, id},
		{"", ""},
		{"short-id", ""},
		{"https://docs.google.com/spreadsheets/d/e/2PACX-1vQ0000000000000000000000/pubhtml", ""},
		{"https://docs.google.com/document/d/" + id + "/edit", ""},
		{"https://evil.example/spreadsheets/d/" + id, ""},
		{"https://docs.google.com.evil.example/spreadsheets/d/" + id, ""},
		{"ftp://docs.google.com/spreadsheets/d/" + id, ""},
		{id + "!", ""},
	} {
		got, err := ParseSpreadsheetRef(tc.input)
		if tc.want == "" {
			if err == nil {
				t.Errorf("%q: want error, got %q", tc.input, got)
			}
			continue
		}
		if err != nil || got != tc.want {
			t.Errorf("%q: got %q %v, want %q", tc.input, got, err, tc.want)
		}
	}
}
