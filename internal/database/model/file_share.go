package model

// FileShare is a download link to a file or folder of a server.
type FileShare struct {
	Id int `json:"id" gorm:"primaryKey;autoIncrement" example:"1"`
	// Token is the secret part of the address.
	Token string `json:"-" gorm:"uniqueIndex;size:64"`
	// Key signs the download tickets handed out behind the link.
	Key    string `json:"-"`
	NodeId int    `json:"-" gorm:"index"`
	Path   string `json:"path" example:"/srv/files/client-guide.pdf"`
	Name   string `json:"name" example:"client-guide.pdf"`
	Dir    bool   `json:"dir" example:"false"`
	Size   int64  `json:"size" example:"2516582"`
	// CreatedAt and ExpiresAt are Unix seconds; ExpiresAt 0 never ends.
	CreatedAt int64 `json:"createdAt" gorm:"autoCreateTime:false" example:"1798700000"`
	ExpiresAt int64 `json:"expiresAt" example:"1798786400"`
	// MaxDownloads 0 is no limit.
	MaxDownloads int    `json:"maxDownloads" example:"5"`
	Downloads    int    `json:"downloads" example:"1"`
	PasswordHash string `json:"-"`
	// Straight links are served by the node itself, which keeps the link under RemoteId.
	Straight  bool   `json:"straight" example:"false"`
	RemoteId  int    `json:"-"`
	RemoteURL string `json:"-"`
}
