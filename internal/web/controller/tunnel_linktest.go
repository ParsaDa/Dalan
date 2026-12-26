package controller

import (
	"github.com/gin-gonic/gin"

	"github.com/mhsanaei/3x-ui/v3/internal/tunnel/linktest"
)

const linkTestToast = "pages.tunnels.toasts.linktest"

func (a *TunnelController) linkTestState(c *gin.Context) {
	jsonObj(c, a.linkTest.State(), nil)
}

func (a *TunnelController) linkTestResponderStart(c *gin.Context) {
	var req struct {
		Engine string `json:"engine"`
		Host   string `json:"host"`
		Port   int    `json:"port"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		jsonMsg(c, I18nWeb(c, linkTestToast), err)
		return
	}
	if err := a.linkTest.StartResponder(req.Engine, req.Host, req.Port); err != nil {
		jsonMsg(c, I18nWeb(c, linkTestToast), err)
		return
	}
	jsonObj(c, a.linkTest.State(), nil)
}

func (a *TunnelController) linkTestResponderStop(c *gin.Context) {
	a.linkTest.StopResponder()
	jsonObj(c, a.linkTest.State(), nil)
}

func (a *TunnelController) linkTestRun(c *gin.Context) {
	var req struct {
		Link    string                    `json:"link"`
		Methods []linktest.LinkTestMethod `json:"methods"`
		Speed   *bool                     `json:"speed"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		jsonMsg(c, I18nWeb(c, linkTestToast), err)
		return
	}
	if err := a.linkTest.StartTest(req.Link, req.Methods, req.Speed == nil || *req.Speed); err != nil {
		jsonMsg(c, I18nWeb(c, linkTestToast), err)
		return
	}
	jsonObj(c, a.linkTest.State(), nil)
}

func (a *TunnelController) linkTestStop(c *gin.Context) {
	a.linkTest.StopTest()
	jsonObj(c, a.linkTest.State(), nil)
}
