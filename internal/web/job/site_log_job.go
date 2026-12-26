package job

import (
	"context"
	"time"

	"github.com/mhsanaei/3x-ui/v3/internal/logger"
	"github.com/mhsanaei/3x-ui/v3/internal/web/service"
)

// SiteLogJob writes the sites of recorded clients and collects those the nodes recorded.
type SiteLogJob struct {
	sites service.SiteLogService
}

func NewSiteLogJob() *SiteLogJob { return &SiteLogJob{} }

func (j *SiteLogJob) Run() {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	if err := j.sites.Tick(ctx); err != nil {
		logger.Warning("sites: round failed:", err)
	}
}
