package job

import (
	"github.com/mhsanaei/3x-ui/v3/internal/logger"
	"github.com/mhsanaei/3x-ui/v3/internal/web/service"
)

// TunnelBackupJob keeps the users of a Dalan tunnel that is down on its first backup that works.
type TunnelBackupJob struct {
	tunnels service.TunnelService
}

func NewTunnelBackupJob() *TunnelBackupJob { return &TunnelBackupJob{} }

func (j *TunnelBackupJob) Run() {
	if err := j.tunnels.FollowBackups(); err != nil {
		logger.Warning("tunnel backup: read tunnels failed:", err)
	}
}
