package template

import (
	"strings"
	"testing"
	"time"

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
			got := Render(tt.tmpl, takenAt, "IMG_1234")
			assert.Equal(t, tt.want, got)
		})
	}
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

	got := Render(TokenOrig, takenAt, `bad/name:with*chars`)
	assert.False(t, strings.ContainsAny(got, `/\:*?"<>|`), "sanitized orig still has forbidden chars: %q", got)
	assert.Equal(t, "badnamewithchars", got)

	long := strings.Repeat("a", MaxOrigLen+50)
	got = Render(TokenOrig, takenAt, long)
	assert.Equal(t, MaxOrigLen, utf8Len(got))
}

func utf8Len(s string) int {
	return len([]rune(s))
}
