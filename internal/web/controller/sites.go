package controller

import (
	"github.com/gin-gonic/gin"

	"github.com/mhsanaei/3x-ui/v3/internal/web/runtime"
	"github.com/mhsanaei/3x-ui/v3/internal/web/service"
)

const (
	siteCheckToast  = "pages.services.toasts.check"
	siteRecordToast = "pages.services.toasts.record"
	maxSiteEmails   = 10_000
)

// SitesController tests which services open from each server and tunnel, and shows the sites of recorded clients.
type SitesController struct {
	checks service.SiteCheckService
	log    service.SiteLogService
}

func NewSitesController(g *gin.RouterGroup) *SitesController {
	a := &SitesController{}
	g.GET("/check", a.state)
	g.POST("/check/start", a.start)
	g.POST("/check/stop", a.stop)
	g.POST("/check/custom", a.custom)
	g.POST("/check/run", a.run)
	g.GET("/visits", a.visits)
	g.GET("/recorded", a.recorded)
	g.POST("/record", a.record)
	g.POST("/sync", a.sync)
	return a
}

func (a *SitesController) state(c *gin.Context) {
	state, err := a.checks.State()
	jsonObj(c, state, err)
}

func (a *SitesController) start(c *gin.Context) {
	var req struct {
		Paths []string `json:"paths"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		jsonMsg(c, I18nWeb(c, siteCheckToast), err)
		return
	}
	if err := a.checks.Start(req.Paths); err != nil {
		jsonMsg(c, I18nWeb(c, siteCheckToast), err)
		return
	}
	a.state(c)
}

func (a *SitesController) stop(c *gin.Context) {
	a.checks.Stop()
	a.state(c)
}

func (a *SitesController) custom(c *gin.Context) {
	var req struct {
		Addresses []string `json:"addresses"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		jsonMsg(c, I18nWeb(c, siteCheckToast), err)
		return
	}
	if err := a.checks.SetCustom(req.Addresses); err != nil {
		jsonMsg(c, I18nWeb(c, siteCheckToast), err)
		return
	}
	a.state(c)
}

func (a *SitesController) run(c *gin.Context) {
	var req runtime.SiteCheckRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		jsonMsg(c, I18nWeb(c, siteCheckToast), err)
		return
	}
	results, err := a.checks.CheckHere(c.Request.Context(), req)
	jsonObj(c, results, err)
}

func (a *SitesController) visits(c *gin.Context) {
	var query service.SiteReportQuery
	if err := c.ShouldBindQuery(&query); err != nil {
		jsonMsg(c, I18nWeb(c, siteRecordToast), err)
		return
	}
	report, err := a.log.Report(query)
	jsonObj(c, report, err)
}

func (a *SitesController) recorded(c *gin.Context) {
	list, err := a.log.Recorded()
	jsonObj(c, list, err)
}

func (a *SitesController) record(c *gin.Context) {
	var req struct {
		Emails []string `json:"emails" binding:"required,min=1,max=500"`
		Enable *bool    `json:"enable" binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		jsonMsg(c, I18nWeb(c, siteRecordToast), err)
		return
	}
	if err := a.log.Record(req.Emails, *req.Enable); err != nil {
		jsonMsg(c, I18nWeb(c, siteRecordToast), err)
		return
	}
	a.recorded(c)
}

func (a *SitesController) sync(c *gin.Context) {
	var req runtime.SiteSyncRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		jsonMsg(c, I18nWeb(c, siteRecordToast), err)
		return
	}
	req.Emails = req.Emails[:min(len(req.Emails), maxSiteEmails)]
	result, err := a.log.Sync(req)
	jsonObj(c, result, err)
}
