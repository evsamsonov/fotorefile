package plan_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/evsamsonov/fotorefile/internal/plan"
	"github.com/evsamsonov/fotorefile/internal/storage"
)

func TestFilesFromRecords_Parent(t *testing.T) {
	recs := []storage.FileRecord{
		{RelPath: "Camera Uploads/2015-08-01/IMG_1.jpg"},
		{RelPath: "IMG_2.jpg"},
	}

	files := plan.FilesFromRecords("/Volumes/Backup/Photos", recs)

	assert.Equal(t, "2015-08-01", files[0].Parent)
	assert.Equal(t, "Photos", files[1].Parent)
}
