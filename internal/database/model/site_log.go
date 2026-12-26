package model

const (
	// SiteLogHere marks a client the admin of this panel records.
	SiteLogHere = ""
	// SiteLogManager marks a client the panel that manages this server records.
	SiteLogManager = "manager"
)

// SiteLogClient is a client whose visited sites are recorded; without a row nothing is kept about them.
type SiteLogClient struct {
	Email string `json:"email" gorm:"primaryKey;size:255"`
	Owner string `json:"owner" gorm:"primaryKey;size:16"`
	Since int64  `json:"since"`
	// SeenAt is when the managing panel last asked for it, so a list nobody renews runs out.
	SeenAt int64 `json:"seenAt"`
}
