package controller

import "github.com/gin-gonic/gin"

const linkTestToast = "pages.tunnels.toasts.linktest"

func (a *TunnelController) linkTestState(c *gin.Context) {
	jsonObj(c, a.linkTest.State(), nil)
}

func (a *TunnelController) linkTestResponderStart(c *gin.Context) {
	var req struct {
		Host string `json:"host"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		jsonMsg(c, I18nWeb(c, linkTestToast), err)
		return
	}
	if err := a.linkTest.StartResponder(req.Host); err != nil {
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
		Link    string   `json:"link"`
		Methods []string `json:"methods"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		jsonMsg(c, I18nWeb(c, linkTestToast), err)
		return
	}
	if err := a.linkTest.StartTest(req.Link, req.Methods); err != nil {
		jsonMsg(c, I18nWeb(c, linkTestToast), err)
		return
	}
	jsonObj(c, a.linkTest.State(), nil)
}

func (a *TunnelController) linkTestStop(c *gin.Context) {
	a.linkTest.StopTest()
	jsonObj(c, a.linkTest.State(), nil)
}
