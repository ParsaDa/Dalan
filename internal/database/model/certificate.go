package model

// Where a stored certificate comes from.
const (
	CertSourceUpload = "upload" // pasted or uploaded by the admin
	CertSourceFile   = "file"   // files another program on this server keeps up to date
	CertSourceACME   = "acme"   // issued and renewed by this panel
)

// Certificate is one entry of the panel's certificate store. The key is never put in an API
// answer and never sent to a node.
type Certificate struct {
	Id        int      `gorm:"primaryKey;autoIncrement"`
	Name      string   `gorm:"uniqueIndex"`
	Source    string   `gorm:"not null"`
	Domains   []string `gorm:"serializer:json"`
	Folder    string   // folder under the store that holds the pair; empty for CertSourceFile
	CertPEM   string   `json:"-"`
	KeyPEM    string   `json:"-"`
	CertFile  string
	KeyFile   string
	Email     string
	Issuer    string
	NotBefore int64
	NotAfter  int64
	LastError string
	CreatedAt int64 `gorm:"autoCreateTime"`
	UpdatedAt int64 `gorm:"autoUpdateTime"`
}
