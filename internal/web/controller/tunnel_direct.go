package controller

import (
	"strconv"

	"github.com/gin-gonic/gin"

	"github.com/mhsanaei/3x-ui/v3/internal/web/service"
	"github.com/mhsanaei/3x-ui/v3/internal/web/session"
)

const directToast = "pages.tunnels.toasts.direct"

// directForm answers with what a tunnel's direct download fields hold, or could hold when it is off.
func (a *TunnelController) directForm(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		jsonMsg(c, I18nWeb(c, directToast), err)
		return
	}
	form, err := a.tunnelService.DirectForm(id, c.Query("fresh") == "true")
	if err != nil {
		jsonMsg(c, I18nWeb(c, directToast), err)
		return
	}
	jsonObj(c, form, nil)
}

func (a *TunnelController) directSave(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		jsonMsg(c, I18nWeb(c, directToast), err)
		return
	}
	var in service.DirectInput
	if err := c.ShouldBindJSON(&in); err != nil {
		jsonMsg(c, I18nWeb(c, directToast), err)
		return
	}
	saved, err := a.tunnelService.SaveDirect(id, session.GetLoginUser(c).Id, in)
	if err != nil {
		jsonMsg(c, I18nWeb(c, directToast), err)
		return
	}
	jsonObj(c, saved, nil)
	notifyClientsChanged()
}

func (a *TunnelController) directCheck(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		jsonMsg(c, I18nWeb(c, directToast), err)
		return
	}
	state, err := a.tunnelService.CheckDirect(c.Request.Context(), id)
	if err != nil {
		jsonMsg(c, I18nWeb(c, directToast), err)
		return
	}
	jsonObj(c, state, nil)
	notifyClientsChanged()
}

func (a *TunnelController) directOff(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		jsonMsg(c, I18nWeb(c, directToast), err)
		return
	}
	replyDone(c, directToast, "pages.tunnels.toasts.updated", a.tunnelService.StopDirect(id))
	notifyClientsChanged()
}
