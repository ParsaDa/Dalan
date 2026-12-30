package controller

import (
	"github.com/gin-gonic/gin"

	"github.com/mhsanaei/3x-ui/v3/internal/web/runtime"
	"github.com/mhsanaei/3x-ui/v3/internal/web/service"
)

const (
	siteCheckToast = "pages.services.toasts.check"
	gameTestToast  = "pages.services.toasts.game"
)

// SitesController tests which services open from each server and tunnel.
type SitesController struct {
	checks service.SiteCheckService
}

func NewSitesController(g *gin.RouterGroup) *SitesController {
	a := &SitesController{}
	g.GET("/check", a.state)
	g.POST("/check/start", a.start)
	g.POST("/check/stop", a.stop)
	g.POST("/check/custom", a.custom)
	g.POST("/check/run", a.run)
	g.GET("/game", a.gameState)
	g.POST("/game/start", a.startGame)
	g.POST("/game/stop", a.stopGame)
	g.POST("/game/run", a.runGame)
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

func (a *SitesController) gameState(c *gin.Context) {
	state, err := a.checks.GameState()
	jsonObj(c, state, err)
}

func (a *SitesController) startGame(c *gin.Context) {
	var req struct {
		Paths  []string `json:"paths"`
		Target string   `json:"target"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		jsonMsg(c, I18nWeb(c, gameTestToast), err)
		return
	}
	if err := a.checks.StartGame(req.Paths, req.Target); err != nil {
		jsonMsg(c, I18nWeb(c, gameTestToast), err)
		return
	}
	a.gameState(c)
}

func (a *SitesController) stopGame(c *gin.Context) {
	a.checks.StopGame()
	a.gameState(c)
}

func (a *SitesController) runGame(c *gin.Context) {
	var req runtime.GamePingRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		jsonMsg(c, I18nWeb(c, gameTestToast), err)
		return
	}
	answer, err := a.checks.PingGameHere(c.Request.Context(), req)
	jsonObj(c, answer, err)
}
