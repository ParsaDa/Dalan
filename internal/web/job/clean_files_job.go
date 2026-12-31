package job

import (
	"github.com/mhsanaei/3x-ui/v3/internal/logger"
	"github.com/mhsanaei/3x-ui/v3/internal/web/service"
)

// CleanFilesJob empties the trash of the file manager after 30 days and drops unfinished uploads.
type CleanFilesJob struct{ files service.FileService }

func NewCleanFilesJob() *CleanFilesJob { return &CleanFilesJob{} }

func (j *CleanFilesJob) Run() {
	if err := j.files.CleanFiles(); err != nil {
		logger.Warning("files:", err)
	}
}
