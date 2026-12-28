package imtext

import (
	"strings"
	"testing"
)

func TestValidateMentions(t *testing.T) {
	maxMention := "@" + strings.Repeat("a", 180)     // 181 runes total (max allowed)
	tooLongMention := "@" + strings.Repeat("a", 181) // 182 runes total (rejected)
	thirtyTwo := make([]Mention, 32)
	var thirtyTwoBody strings.Builder
	offset := 0
	for i := range thirtyTwo {
		tok := "@u"
		thirtyTwoBody.WriteString(tok)
		thirtyTwo[i] = Mention{UserID: "u1", Start: offset, End: offset + len(tok)}
		offset += len(tok)
		thirtyTwoBody.WriteByte(' ')
		offset++
	}
	thirtyThree := append(append([]Mention{}, thirtyTwo...), Mention{UserID: "u1", Start: offset, End: offset + 2})
	thirtyThreeBody := thirtyTwoBody.String() + "@u"

	cases := []struct {
		name     string
		body     string
		mentions []Mention
		wantErr  bool
	}{
		{
			name:     "empty mentions allowed",
			body:     "plain message",
			mentions: nil,
			wantErr:  false,
		},
		{
			name:     "single ascii mention",
			body:     "hello @alice!",
			mentions: []Mention{{UserID: "user-1", Start: 6, End: 12}},
			wantErr:  false,
		},
		{
			name: "utf16 surrogate pair emoji before cjk mention",
			// "😀" is 2 UTF-16 code units; " " is 1; "@林远" is 3 UTF-16 code units -> [3, 6)
			body:     "😀 @林远 你好",
			mentions: []Mention{{UserID: "user-cjk", Start: 3, End: 6}},
			wantErr:  false,
		},
		{
			name: "multiple ordered non-overlapping mentions with surrogate pairs",
			// "🚀" [0..2), " " [2..3), "@a" [3..5), " " [5..6), "😀" [6..8), "@b" [8..10)
			body: "🚀 @a 😀@b",
			mentions: []Mention{
				{UserID: "u-a", Start: 3, End: 5},
				{UserID: "u-b", Start: 8, End: 10},
			},
			wantErr: false,
		},
		{
			name:     "adjacent non-overlapping mentions",
			body:     "@ab@cd",
			mentions: []Mention{{UserID: "u1", Start: 0, End: 3}, {UserID: "u2", Start: 3, End: 6}},
			wantErr:  false,
		},
		{
			name:     "exact 32 mentions allowed",
			body:     thirtyTwoBody.String(),
			mentions: thirtyTwo,
			wantErr:  false,
		},
		{
			name:     "33 mentions rejected",
			body:     thirtyThreeBody,
			mentions: thirtyThree,
			wantErr:  true,
		},
		{
			name:     "invalid utf8 body rejected",
			body:     string([]byte{0xff, '@', 'a'}),
			mentions: []Mention{{UserID: "u1", Start: 1, End: 3}},
			wantErr:  true,
		},
		{
			name:     "mid surrogate pair start offset rejected",
			body:     "😀@alice",
			mentions: []Mention{{UserID: "u1", Start: 1, End: 8}},
			wantErr:  true,
		},
		{
			name:     "out of bounds end offset rejected",
			body:     "@alice",
			mentions: []Mention{{UserID: "u1", Start: 0, End: 7}},
			wantErr:  true,
		},
		{
			name:     "negative start rejected",
			body:     "@alice",
			mentions: []Mention{{UserID: "u1", Start: -1, End: 6}},
			wantErr:  true,
		},
		{
			name:     "empty range rejected",
			body:     "@alice",
			mentions: []Mention{{UserID: "u1", Start: 2, End: 2}},
			wantErr:  true,
		},
		{
			name: "overlapping ranges rejected",
			body: "@alice @bob",
			mentions: []Mention{
				{UserID: "u1", Start: 0, End: 8},
				{UserID: "u2", Start: 7, End: 11},
			},
			wantErr: true,
		},
		{
			name: "unsorted ranges rejected",
			body: "@alice @bob",
			mentions: []Mention{
				{UserID: "u2", Start: 7, End: 11},
				{UserID: "u1", Start: 0, End: 6},
			},
			wantErr: true,
		},
		{
			name:     "empty user id rejected",
			body:     "@alice",
			mentions: []Mention{{UserID: "", Start: 0, End: 6}},
			wantErr:  true,
		},
		{
			name:     "user id over 128 bytes rejected",
			body:     "@alice",
			mentions: []Mention{{UserID: strings.Repeat("x", 129), Start: 0, End: 6}},
			wantErr:  true,
		},
		{
			name:     "exact 128 byte user id allowed",
			body:     "@alice",
			mentions: []Mention{{UserID: strings.Repeat("x", 128), Start: 0, End: 6}},
			wantErr:  false,
		},
		{
			name:     "missing at prefix rejected",
			body:     "alice",
			mentions: []Mention{{UserID: "u1", Start: 0, End: 5}},
			wantErr:  true,
		},
		{
			name:     "bare at symbol rejected",
			body:     "@ ",
			mentions: []Mention{{UserID: "u1", Start: 0, End: 1}},
			wantErr:  true,
		},
		{
			name:     "exact 181 rune mention allowed",
			body:     maxMention,
			mentions: []Mention{{UserID: "u1", Start: 0, End: len(maxMention)}},
			wantErr:  false,
		},
		{
			name:     "182 rune mention rejected",
			body:     tooLongMention,
			mentions: []Mention{{UserID: "u1", Start: 0, End: len(tooLongMention)}},
			wantErr:  true,
		},
		{
			name:     "newline inside mention text rejected",
			body:     "@ali\nce",
			mentions: []Mention{{UserID: "u1", Start: 0, End: 7}},
			wantErr:  true,
		},
		{
			name:     "tab inside mention text rejected",
			body:     "@ali\tce",
			mentions: []Mention{{UserID: "u1", Start: 0, End: 7}},
			wantErr:  true,
		},
		{
			name:     "carriage return inside mention text rejected",
			body:     "@ali\rce",
			mentions: []Mention{{UserID: "u1", Start: 0, End: 7}},
			wantErr:  true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := ValidateMentions(tc.body, tc.mentions)
			if tc.wantErr && err == nil {
				t.Fatalf("ValidateMentions(%q, %+v) = nil, want error", tc.body, tc.mentions)
			}
			if !tc.wantErr && err != nil {
				t.Fatalf("ValidateMentions(%q, %+v) = %v, want nil", tc.body, tc.mentions, err)
			}
		})
	}
}
