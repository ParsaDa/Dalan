package controller

import (
	"strconv"

	"github.com/gin-gonic/gin"

	"github.com/mhsanaei/3x-ui/v3/internal/web/service"
)

// CertificateController is the API of the certificate section.
type CertificateController struct {
	certificates service.CertificateService
}

func NewCertificateController(g *gin.RouterGroup) *CertificateController {
	a := &CertificateController{}
	g.GET("/list", a.list)
	g.POST("/upload", a.upload)
	g.POST("/link", a.link)
	g.POST("/issue", a.issue)
	g.POST("/renew/:id", a.renew)
	g.POST("/del/:id", a.del)
	return a
}

type uploadCertificateBody struct {
	Id          int    `json:"id" form:"id"`
	Name        string `json:"name" form:"name"`
	Certificate string `json:"certificate" form:"certificate"`
	Key         string `json:"key" form:"key"`
}

type linkCertificateBody struct {
	Name     string `json:"name" form:"name"`
	CertFile string `json:"certFile" form:"certFile"`
	KeyFile  string `json:"keyFile" form:"keyFile"`
}

type issueCertificateBody struct {
	Name    string   `json:"name" form:"name"`
	Domains []string `json:"domains" form:"domains"`
	Email   string   `json:"email" form:"email"`
}

func (a *CertificateController) list(c *gin.Context) {
	list, err := a.certificates.List()
	jsonObj(c, list, err)
}

func (a *CertificateController) upload(c *gin.Context) {
	var body uploadCertificateBody
	id, err := 0, c.ShouldBind(&body)
	if err == nil {
		id, err = a.certificates.Upload(body.Id, body.Name, body.Certificate, body.Key)
	}
	jsonMsgObj(c, certificateMsg(c, "certificates.toasts.saved", err), id, err)
}

func (a *CertificateController) link(c *gin.Context) {
	var body linkCertificateBody
	id, err := 0, c.ShouldBind(&body)
	if err == nil {
		id, err = a.certificates.Link(body.Name, body.CertFile, body.KeyFile)
	}
	jsonMsgObj(c, certificateMsg(c, "certificates.toasts.saved", err), id, err)
}

func (a *CertificateController) issue(c *gin.Context) {
	var body issueCertificateBody
	id, err := 0, c.ShouldBind(&body)
	if err == nil {
		id, err = a.certificates.Issue(body.Name, body.Domains, body.Email)
	}
	jsonMsgObj(c, certificateMsg(c, "certificates.toasts.issuing", err), id, err)
}

func (a *CertificateController) renew(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err == nil {
		err = a.certificates.Renew(id)
	}
	jsonMsg(c, certificateMsg(c, "certificates.toasts.issuing", err), err)
}

func (a *CertificateController) del(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err == nil {
		err = a.certificates.Delete(id)
	}
	jsonMsg(c, certificateMsg(c, "certificates.toasts.deleted", err), err)
}

// certificateMsg keeps "saved" out of the answer to a request that failed.
func certificateMsg(c *gin.Context, done string, err error) string {
	if err != nil {
		return I18nWeb(c, "somethingWentWrong")
	}
	return I18nWeb(c, done)
}
