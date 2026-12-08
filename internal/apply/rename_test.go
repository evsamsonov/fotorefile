package apply

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRenameNoReplace_RefusesExisting(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "src.bin")
	dst := filepath.Join(dir, "dst.bin")
	require.NoError(t, os.WriteFile(src, []byte("new"), 0o644))
	require.NoError(t, os.WriteFile(dst, []byte("keep-me"), 0o644))

	err := renameNoReplace(src, dst)
	assert.ErrorIs(t, err, ErrExists)

	got, err := os.ReadFile(dst)
	require.NoError(t, err)
	assert.Equal(t, "keep-me", string(got))
	_, err = os.Stat(src)
	assert.NoError(t, err, "source must remain when rename is refused")
}

func TestWrapRenameError(t *testing.T) {
	cases := []struct {
		name       string
		err        error
		wantErr    error
		wantSubstr string
		keepErrno  bool
	}{
		{
			name:       "destination exists",
			err:        syscall.EEXIST,
			wantErr:    ErrExists,
			wantSubstr: "already exists",
		},
		{
			name:       "EINVAL means unsupported exclusive rename",
			err:        syscall.EINVAL,
			wantErr:    ErrRenameUnsupported,
			wantSubstr: "exFAT",
			keepErrno:  true,
		},
		{
			name:       "ENOTSUP means unsupported exclusive rename",
			err:        syscall.ENOTSUP,
			wantErr:    ErrRenameUnsupported,
			wantSubstr: "exFAT",
			keepErrno:  true,
		},
		{
			name:       "EOPNOTSUPP means unsupported exclusive rename",
			err:        syscall.EOPNOTSUPP,
			wantErr:    ErrRenameUnsupported,
			wantSubstr: "exFAT",
			keepErrno:  true,
		},
		{
			name:       "other errno keeps a plain rename message",
			err:        syscall.EACCES,
			wantErr:    syscall.EACCES,
			wantSubstr: "rename",
			keepErrno:  true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := wrapRenameError("old.bin", "new.bin", tc.err)

			assert.ErrorIs(t, err, tc.wantErr)
			if tc.keepErrno {
				assert.ErrorIs(t, err, tc.err, "original errno must stay in the chain")
			}
			assert.Contains(t, err.Error(), tc.wantSubstr)
		})
	}
}
