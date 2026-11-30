package model

const (
	SettingSenderCompanyName = "sender_company_name"
	SettingSenderAddress     = "sender_address"
	SettingSenderName        = "sender_name"
	SettingSenderPhone       = "sender_phone"
)

// SenderInfo represents the global company sender contact block printed on shipping labels.
type SenderInfo struct {
	CompanyName string `json:"company_name"`
	Address     string `json:"address"`
	Name        string `json:"name"`
	Phone       string `json:"phone"`
}
