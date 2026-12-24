// Package apitypes defines the JSON payloads shared by the fg-b server and the
// desktop client.
package apitypes

type User struct {
	ID           int64        `json:"id"`
	Email        string       `json:"email"`
	TenantName   string       `json:"tenantName"`
	YSMode       string       `json:"ysMode"`
	YSApiKey     string       `json:"ysApiKey"`
	YSPath       string       `json:"ysPath"`
	ProfilesDir  string       `json:"profilesDir"`
	LaunchConfig LaunchConfig `json:"launchConfig"`
	CreatedAt    string       `json:"createdAt"`
}

// LaunchConfig is the tenant-wide launch configuration applied to every
// environment the desktop client starts.
type LaunchConfig struct {
	Enabled       bool   `json:"enabled"`
	ProxyMode     string `json:"proxyMode"` // "off" | "system" | "proxy"
	ProxyID       int64  `json:"proxyId"`
	DisableImages bool   `json:"disableImages"`
	StartURL      string `json:"startUrl"`
}

type AuthResponse struct {
	Token string `json:"token"`
	User  User   `json:"user"`
}

type Credentials struct {
	Email      string `json:"email"`
	Password   string `json:"password"`
	TenantName string `json:"tenantName,omitempty"`
}

type SettingsRequest struct {
	YSMode      string `json:"ysMode"`
	YSApiKey    string `json:"ysApiKey"`
	YSPath      string `json:"ysPath"`
	ProfilesDir string `json:"profilesDir"`
}

type Proxy struct {
	ID        int64  `json:"id"`
	Name      string `json:"name"`
	Type      string `json:"type"`
	Host      string `json:"host"`
	Port      int    `json:"port"`
	Username  string `json:"username"`
	Password  string `json:"password"`
	Remark    string `json:"remark"`
	CreatedAt string `json:"createdAt"`
	UpdatedAt string `json:"updatedAt"`
}

type ProxyList struct {
	Proxies []Proxy `json:"proxies"`
}

type Group struct {
	ID          int64  `json:"id"`
	Name        string `json:"name"`
	Sort        int    `json:"sort"`
	WindowCount int    `json:"windowCount"`
	CreatedAt   string `json:"createdAt"`
	UpdatedAt   string `json:"updatedAt"`
}

type GroupList struct {
	Groups []Group `json:"groups"`
}

type Account struct {
	ID            int64  `json:"id"`
	AccountType   string `json:"accountType"`
	Username      string `json:"username"`
	Password      string `json:"password"`
	Email         string `json:"email"`
	Phone         string `json:"phone"`
	PlatformUID   string `json:"platformUid"`
	HomepageURL   string `json:"homepageUrl"`
	TwoFASecret   string `json:"twoFaSecret"`
	RecoveryEmail string `json:"recoveryEmail"`
	Remark        string `json:"remark"`
	CreatedAt     string `json:"createdAt"`
	UpdatedAt     string `json:"updatedAt"`
}

type AccountList struct {
	Accounts []Account `json:"accounts"`
}

type Environment struct {
	ID              int64   `json:"id"`
	Mode            string  `json:"mode"`
	BrowserID       int64   `json:"browserId"`
	ProfileID       string  `json:"profileId"`
	ProfileName     string  `json:"profileName"`
	GroupID         int64   `json:"groupId"`
	GroupName       string  `json:"groupName"`
	ProxyID         *int64  `json:"proxyId"`
	ProxyName       string  `json:"proxyName"`
	AccountIDs      []int64 `json:"accountIds"`
	BrowserVersion  string  `json:"browserVersion"`
	PlatformVersion string  `json:"platformVersion,omitempty"`
	OSName          int     `json:"osName"`
	OSVersion       int     `json:"osVersion"`
	Tabs            string  `json:"tabs"`
	Status          int     `json:"status"`
	LastIP          string  `json:"lastIp"`
	ProfileDir      string  `json:"profileDir"`
	FPSeed          string  `json:"fpseed"`
	Timezone        string  `json:"timezone"`
	Lang            string  `json:"lang"`
	AcceptLang      string  `json:"acceptLang"`
	ExtraArgs       string  `json:"extraArgs"`
	CreatedAt       string  `json:"createdAt"`
	UpdatedAt       string  `json:"updatedAt"`
}

type EnvironmentList struct {
	Environments []Environment `json:"environments"`
}

type EnvironmentStateRequest struct {
	Status int    `json:"status"`
	LastIP string `json:"lastIp"`
}

type ErrorResponse struct {
	Error string `json:"error"`
}
