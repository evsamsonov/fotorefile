package template

import (
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/stretchr/testify/assert"
)

func TestRender(t *testing.T) {
	takenAt := time.Date(2019, 4, 12, 14, 30, 59, 0, time.UTC)

	tests := []struct {
		name string
		tmpl string
		want string
	}{
		{
			name: "yyyy",
			tmpl: TokenYYYY,
			want: "2019",
		},
		{
			name: "mm",
			tmpl: TokenMM,
			want: "04",
		},
		{
			name: "dd",
			tmpl: TokenDD,
			want: "12",
		},
		{
			name: "hhmmss",
			tmpl: TokenHHMMSS,
			want: "143059",
		},
		{
			name: "hh",
			tmpl: TokenHH,
			want: "14",
		},
		{
			name: "min",
			tmpl: TokenMin,
			want: "30",
		},
		{
			name: "ss",
			tmpl: TokenSS,
			want: "59",
		},
		{
			name: "orig",
			tmpl: TokenOrig,
			want: "IMG_1234",
		},
		{
			name: "mixed literals",
			tmpl: "shot-{yyyy}{mm}{dd}-{hh}:{min}:{ss}-{orig}",
			want: "shot-20190412-14:30:59-IMG_1234",
		},
		{
			name: "default year/month",
			tmpl: DefaultStructure,
			want: "2019/2019-04",
		},
		{
			name: "year/month explicit",
			tmpl: StructureYearMonth,
			want: "2019/2019-04",
		},
		{
			name: "year/month/day",
			tmpl: StructureYearMonthDay,
			want: "2019/2019-04/2019-04-12",
		},
		{
			name: "year only",
			tmpl: StructureYear,
			want: "2019",
		},
		{
			name: "custom path",
			tmpl: "{yyyy}/{mm}",
			want: "2019/04",
		},
		{
			name: "default name",
			tmpl: DefaultName,
			want: "2019-04-12_143059_IMG_1234",
		},
		{
			name: "date_time_orig explicit",
			tmpl: NameDateTimeOrig,
			want: "2019-04-12_143059_IMG_1234",
		},
		{
			name: "date_time only",
			tmpl: NameDateTime,
			want: "2019-04-12_143059",
		},
		{
			name: "keep original",
			tmpl: NameKeepOriginal,
			want: "IMG_1234",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := Render(tt.tmpl, takenAt, "IMG_1234", "")
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestRenderParent(t *testing.T) {
	takenAt := time.Date(2019, 4, 12, 14, 30, 59, 0, time.UTC)

	assert.Equal(t, "2019/2015-08-01", Render("{yyyy}/{parent}", takenAt, "IMG_1234", "2015-08-01"))
	assert.Equal(t, "2015-08-01_IMG_1234", Render("{parent}_{orig}", takenAt, "IMG_1234", "2015-08-01"))
	assert.Equal(t, "2019/", Render("{yyyy}/{parent}", takenAt, "IMG_1234", ""))
	assert.Equal(t, "badname", Render(TokenParent, takenAt, "", `bad/name`))
	assert.Len(t, Render(TokenParent, takenAt, "", strings.Repeat("a", MaxOrigBytes+50)), MaxOrigBytes)
}

func TestLowerExt(t *testing.T) {
	tests := []struct {
		name string
		ext  string
		want string
	}{
		{
			name: "dot jpg upper",
			ext:  ".JPG",
			want: ".jpg",
		},
		{
			name: "jpg without dot",
			ext:  "JPG",
			want: ".jpg",
		},
		{
			name: "mixed",
			ext:  ".HeIc",
			want: ".heic",
		},
		{
			name: "already lower",
			ext:  ".jpg",
			want: ".jpg",
		},
		{
			name: "empty",
			ext:  "",
			want: "",
		},
		{
			name: "dot only",
			ext:  ".",
			want: "",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := LowerExt(tt.ext)
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestValidateOK(t *testing.T) {
	tests := []struct {
		name string
		tmpl string
		kind Kind
	}{
		{
			name: "default structure",
			tmpl: DefaultStructure,
			kind: KindPath,
		},
		{
			name: "year/month/day",
			tmpl: StructureYearMonthDay,
			kind: KindPath,
		},
		{
			name: "year",
			tmpl: StructureYear,
			kind: KindPath,
		},
		{
			name: "custom path",
			tmpl: "{yyyy}/{mm}",
			kind: KindPath,
		},
		{
			name: "path without slash",
			tmpl: "{yyyy}-{mm}-{dd}",
			kind: KindPath,
		},
		{
			name: "default name",
			tmpl: DefaultName,
			kind: KindName,
		},
		{
			name: "date time name",
			tmpl: NameDateTime,
			kind: KindName,
		},
		{
			name: "keep original",
			tmpl: NameKeepOriginal,
			kind: KindName,
		},
		{
			name: "custom name",
			tmpl: "{yyyy}{mm}{dd}_{orig}",
			kind: KindName,
		},
		{
			name: "path with parent",
			tmpl: "{yyyy}/{parent}",
			kind: KindPath,
		},
		{
			name: "name with parent",
			tmpl: "{parent}_{orig}",
			kind: KindName,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.NoError(t, Validate(tt.tmpl, tt.kind))
		})
	}
}

func TestValidateError(t *testing.T) {
	tests := []struct {
		name string
		tmpl string
		kind Kind
	}{
		{
			name: "backslash in name",
			tmpl: `foo\{yyyy}`,
			kind: KindName,
		},
		{
			name: "colon in name",
			tmpl: "{yyyy}:{mm}",
			kind: KindName,
		},
		{
			name: "star in name",
			tmpl: "{yyyy}*x",
			kind: KindName,
		},
		{
			name: "question in name",
			tmpl: "{yyyy}?",
			kind: KindName,
		},
		{
			name: "quote in name",
			tmpl: `{yyyy}"x`,
			kind: KindName,
		},
		{
			name: "lt in name",
			tmpl: "{yyyy}<x",
			kind: KindName,
		},
		{
			name: "gt in name",
			tmpl: "{yyyy}>x",
			kind: KindName,
		},
		{
			name: "pipe in name",
			tmpl: "{yyyy}|x",
			kind: KindName,
		},
		{
			name: "slash in name",
			tmpl: "{yyyy}/{mm}",
			kind: KindName,
		},
		{
			name: "nul in name",
			tmpl: "a\x00{yyyy}",
			kind: KindName,
		},
		{
			name: "backslash in path",
			tmpl: `{yyyy}\{mm}`,
			kind: KindPath,
		},
		{
			name: "star in path segment",
			tmpl: "{yyyy}/*",
			kind: KindPath,
		},
		{
			name: "colon in path",
			tmpl: "{yyyy}:{mm}",
			kind: KindPath,
		},
		{
			name: "dotdot segment",
			tmpl: "{yyyy}/../{mm}",
			kind: KindPath,
		},
		{
			name: "dot segment",
			tmpl: "{yyyy}/./{mm}",
			kind: KindPath,
		},
		{
			name: "constant name",
			tmpl: "photo",
			kind: KindName,
		},
		{
			name: "empty name",
			tmpl: "",
			kind: KindName,
		},
		{
			name: "path without date token",
			tmpl: "archive/{orig}",
			kind: KindPath,
		},
		{
			name: "path with parent but no date token",
			tmpl: "{parent}",
			kind: KindPath,
		},
		{
			name: "path constant",
			tmpl: "photos",
			kind: KindPath,
		},
		{
			name: "empty path",
			tmpl: "",
			kind: KindPath,
		},
		{
			name: "unknown token name",
			tmpl: "{foo}_{orig}",
			kind: KindName,
		},
		{
			name: "unknown token path",
			tmpl: "{yyyy}/{foo}",
			kind: KindPath,
		},
		{
			name: "unclosed brace",
			tmpl: "{yyyy",
			kind: KindPath,
		},
		{
			name: "empty path segment",
			tmpl: "{yyyy}//{mm}",
			kind: KindPath,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := Validate(tt.tmpl, tt.kind)
			assert.Error(t, err)
		})
	}
}

func TestSanitizeOrig(t *testing.T) {
	takenAt := time.Date(2019, 4, 12, 14, 30, 59, 0, time.UTC)

	got := Render(TokenOrig, takenAt, `bad/name:with*chars`, "")
	assert.False(t, strings.ContainsAny(got, `/\:*?"<>|`), "sanitized orig still has forbidden chars: %q", got)
	assert.Equal(t, "badnamewithchars", got)

	long := strings.Repeat("a", MaxOrigBytes+50)
	assert.Len(t, Render(TokenOrig, takenAt, long, ""), MaxOrigBytes)

	tests := []struct {
		name string
		orig string
	}{
		{
			name: "cyrillic",
			orig: strings.Repeat("фото", 100),
		},
		{
			name: "emoji",
			orig: strings.Repeat("📷", 100),
		},
		{
			name: "mixed",
			orig: strings.Repeat("фото📷", 60),
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rendered := Render(TokenOrig, takenAt, tt.orig, "")
			assert.True(t, utf8.ValidString(rendered), "invalid UTF-8: %q", rendered)
			assert.LessOrEqual(t, len(rendered), MaxOrigBytes)
		})
	}
}

func TestTruncateOrigBytes(t *testing.T) {
	// Rune size decides how much of the input fits; the result is always a
	// rune-aligned prefix of the input.
	tests := []struct {
		name     string
		orig     string
		maxBytes int
		wantLen  int
	}{
		{
			name:     "ascii fills budget",
			orig:     strings.Repeat("a", 10),
			maxBytes: 4,
			wantLen:  4,
		},
		{
			name:     "cyrillic fits whole runes",
			orig:     strings.Repeat("ф", 10),
			maxBytes: 5,
			wantLen:  4,
		},
		{
			name:     "emoji never split",
			orig:     strings.Repeat("📷", 10),
			maxBytes: 6,
			wantLen:  4,
		},
		{
			name:     "rune larger than budget yields empty",
			orig:     "📷",
			maxBytes: 3,
			wantLen:  0,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := truncateOrigBytes(tt.orig, tt.maxBytes)
			assert.Len(t, got, tt.wantLen)
			assert.True(t, utf8.ValidString(got), "invalid UTF-8: %q", got)
			assert.Equal(t, []rune(tt.orig)[:len([]rune(got))], []rune(got))
		})
	}
}
