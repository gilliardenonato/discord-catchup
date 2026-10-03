package catchup

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"
)

// oauthToken is what Discord's oauth2/token endpoint returns, trimmed to
// the fields we actually use.
type oauthToken struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
	ExpiresIn    int    `json:"expires_in"`
}

// oauthHTTPClient has an explicit timeout: http.PostForm's default client
// has none, so a stalled connection (Discord unreachable, network hang)
// would otherwise block whichever Wails-bound call triggered it forever.
var oauthHTTPClient = &http.Client{Timeout: 15 * time.Second}

func postTokenRequest(form url.Values) (DiscordToken, error) {
	resp, err := oauthHTTPClient.PostForm("https://discord.com/api/oauth2/token", form)
	if err != nil {
		return DiscordToken{}, fmt.Errorf("oauth2/token request: %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return DiscordToken{}, fmt.Errorf("reading oauth2/token response: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return DiscordToken{}, fmt.Errorf("oauth2/token returned %d: %s", resp.StatusCode, string(body))
	}

	var parsed oauthToken
	if err := json.Unmarshal(body, &parsed); err != nil {
		return DiscordToken{}, fmt.Errorf("decode oauth2/token response (%q): %w", string(body), err)
	}
	if parsed.AccessToken == "" {
		return DiscordToken{}, fmt.Errorf("oauth2/token response had no access_token: %s", string(body))
	}

	return DiscordToken{
		AccessToken:  parsed.AccessToken,
		RefreshToken: parsed.RefreshToken,
		ExpiresAt:    time.Now().Add(time.Duration(parsed.ExpiresIn) * time.Second),
	}, nil
}

// ExchangeCodeForToken trades the RPC AUTHORIZE code for an access token via
// Discord's normal OAuth2 token endpoint. redirectURI must exactly match one
// registered under OAuth2 > Redirects for the application.
func ExchangeCodeForToken(clientID, clientSecret, redirectURI, code string) (DiscordToken, error) {
	form := url.Values{}
	form.Set("client_id", clientID)
	form.Set("client_secret", clientSecret)
	form.Set("grant_type", "authorization_code")
	form.Set("code", code)
	form.Set("redirect_uri", redirectURI)
	return postTokenRequest(form)
}

// RefreshAccessToken exchanges a previously issued refresh_token for a new
// access token, without needing the user to approve anything again: this
// is what lets the app reconnect automatically in the background.
func RefreshAccessToken(clientID, clientSecret, refreshToken string) (DiscordToken, error) {
	form := url.Values{}
	form.Set("client_id", clientID)
	form.Set("client_secret", clientSecret)
	form.Set("grant_type", "refresh_token")
	form.Set("refresh_token", refreshToken)
	return postTokenRequest(form)
}
