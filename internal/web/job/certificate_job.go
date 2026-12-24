package job

import (
	"time"

	"github.com/mhsanaei/3x-ui/v3/internal/logger"
	"github.com/mhsanaei/3x-ui/v3/internal/web/service"
)

// CertificateJob re-reads linked certificate files and renews what this panel issued.
type CertificateJob struct{ certificates service.CertificateService }

func NewCertificateJob() *CertificateJob { return &CertificateJob{} }

func (j *CertificateJob) Run() {
	if err := j.certificates.Sync(); err != nil {
		logger.Warning("certificates:", err)
	}
	if err := j.certificates.RenewDue(time.Now()); err != nil {
		logger.Warning("certificates: renew:", err)
	}
}
