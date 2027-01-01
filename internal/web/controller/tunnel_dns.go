package controller

import (
	"strconv"

	"github.com/gin-gonic/gin"

	"github.com/mhsanaei/3x-ui/v3/internal/web/service"
)

func (a *TunnelController) initDNSRouter(g *gin.RouterGroup) {
	g.GET("/dns", a.dnsList)
	g.GET("/dns/setup", a.dnsSetup)
	g.GET("/dns/cloudflare", a.dnsCloudflare)
	g.GET("/dns/scan", a.dnsScan)

	g.POST("/dns/scan/:id", a.dnsScanStart)
	g.POST("/dns/scan/finish", a.dnsScanFinish)
	g.POST("/dns/setup", a.dnsSetupStart)
	g.POST("/dns/setup/stop", a.dnsSetupStop)
	g.POST("/dns/cloudflare", a.dnsCloudflareSave)
	g.POST("/dns/cloudflare/forget", a.dnsCloudflareForget)
	g.POST("/dns/update/:id", a.dnsUpdate)
	g.POST("/dns/del/:id", a.dnsDelete)
}

func (a *TunnelController) dnsList(c *gin.Context) {
	list, err := a.tunnelService.DNSTunnels()
	if err != nil {
		jsonMsg(c, I18nWeb(c, "pages.tunnels.toasts.list"), err)
		return
	}
	jsonObj(c, list, nil)
}

func (a *TunnelController) dnsSetup(c *gin.Context) { jsonObj(c, a.tunnelService.DNSSetup(), nil) }

func (a *TunnelController) dnsCloudflare(c *gin.Context) {
	jsonObj(c, a.tunnelService.Cloudflare(), nil)
}

func (a *TunnelController) dnsSetupStart(c *gin.Context) {
	var req service.DNSSetupRequest
	err := c.ShouldBindJSON(&req)
	if err == nil {
		err = a.tunnelService.StartDNSSetup(req)
	}
	if err != nil {
		jsonMsg(c, I18nWeb(c, "masterDns.toast.setup"), err)
		return
	}
	jsonObj(c, a.tunnelService.DNSSetup(), nil)
}

func (a *TunnelController) dnsSetupStop(c *gin.Context) {
	a.tunnelService.StopDNSSetup()
	jsonObj(c, a.tunnelService.DNSSetup(), nil)
}

func (a *TunnelController) dnsCloudflareSave(c *gin.Context) {
	var req struct {
		Token string `json:"token"`
	}
	state, err := service.CloudflareState{}, c.ShouldBindJSON(&req)
	if err == nil {
		state, err = a.tunnelService.SaveCloudflareToken(req.Token)
	}
	if err != nil {
		jsonMsg(c, I18nWeb(c, "masterDns.toast.token"), err)
		return
	}
	jsonMsgObj(c, I18nWeb(c, "masterDns.toast.tokenSaved"), state, nil)
}

func (a *TunnelController) dnsCloudflareForget(c *gin.Context) {
	replyDone(c, "masterDns.toast.token", "masterDns.toast.tokenForgotten", a.tunnelService.ForgetCloudflareToken())
}

func (a *TunnelController) dnsScan(c *gin.Context) { jsonObj(c, a.tunnelService.DNSScan(), nil) }

func (a *TunnelController) dnsScanStart(c *gin.Context) {
	var req struct {
		List string `json:"list"`
	}
	id, err := strconv.Atoi(c.Param("id"))
	if err == nil {
		err = c.ShouldBindJSON(&req)
	}
	if err == nil {
		err = a.tunnelService.StartDNSScan(id, req.List)
	}
	if err != nil {
		jsonMsg(c, I18nWeb(c, "masterDns.toast.scan"), err)
		return
	}
	a.dnsScan(c)
}

func (a *TunnelController) dnsScanFinish(c *gin.Context) {
	a.tunnelService.FinishDNSScan()
	a.dnsScan(c)
}

func (a *TunnelController) dnsUpdate(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	var edit service.DNSEdit
	if err == nil {
		err = c.ShouldBindJSON(&edit)
	}
	if err == nil {
		_, err = a.tunnelService.EditDNS(id, edit)
	}
	replyDone(c, "pages.tunnels.toasts.update", "pages.tunnels.toasts.updated", err)
}

func (a *TunnelController) dnsDelete(c *gin.Context) {
	var req struct {
		Records bool `json:"records"`
		Here    bool `json:"here"`
	}
	id, err := strconv.Atoi(c.Param("id"))
	if err == nil {
		err = c.ShouldBindJSON(&req)
	}
	if err == nil {
		err = a.tunnelService.DeleteDNS(id, req.Records, req.Here)
	}
	replyDone(c, "pages.tunnels.toasts.del", "pages.tunnels.toasts.deleted", err)
}
