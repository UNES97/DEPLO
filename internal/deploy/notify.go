package deploy

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/smtp"
	"net/url"
	"strings"
	"time"
)

// Notification settings, stored encrypted under this key.
type Notify struct {
	// URL is a Slack or Discord webhook, a Telegram sendMessage URL, or smtp://user:password@host:587?to=address.
	URL string `json:"url"`
	// Successes also sends a message when a deployment goes live, not only when one fails.
	Successes bool `json:"successes"`
}

func ValidateNotifyURL(raw string) error {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return errors.New("enter a webhook URL or an smtp:// address")
	}
	if u.Scheme == "smtp" && u.Query().Get("to") != "" || u.Scheme == "https" {
		return nil
	}
	return errors.New("use an https:// webhook URL, or smtp://user:password@host:587?to=you@example.com")
}

func (e *Engine) Notification(ctx context.Context) (Notify, bool) {
	var sealed string
	var n Notify
	if e.DB.QueryRow(ctx, `SELECT value FROM settings WHERE key='notify'`).Scan(&sealed) != nil {
		return n, false
	}
	plain, err := e.Box.Open(sealed)
	return n, err == nil && json.Unmarshal([]byte(plain), &n) == nil
}

// Send delivers a plain text message to the configured destination.
func Send(ctx context.Context, destination, text string) error {
	u, err := url.Parse(destination)
	if err != nil {
		return err
	}
	if u.Scheme == "smtp" {
		to := u.Query().Get("to")
		password, _ := u.User.Password()
		var auth smtp.Auth
		if u.User.Username() != "" {
			auth = smtp.PlainAuth("", u.User.Username(), password, u.Hostname())
		}
		from := u.Query().Get("from")
		if from == "" {
			from = to
		}
		subject, _, _ := strings.Cut(text, "\n")
		message := fmt.Sprintf("From: %s\r\nTo: %s\r\nSubject: %s\r\nContent-Type: text/plain; charset=utf-8\r\n\r\n%s\r\n",
			from, to, strings.ReplaceAll(subject, "\r", ""), text)
		return smtp.SendMail(u.Host, auth, from, []string{to}, []byte(message))
	}

	// Slack reads "text", Discord reads "content" and Telegram reads "text" beside the chat_id in the URL.
	payload := map[string]string{"text": text}
	if strings.HasSuffix(u.Hostname(), "discord.com") {
		if len(text) > 1900 {
			text = text[:1900]
		}
		payload = map[string]string{"content": text}
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, destination, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		// The URL holds a secret, so it is left out of the error.
		return errors.New("could not reach the destination")
	}
	res.Body.Close()
	if res.StatusCode >= 300 {
		return fmt.Errorf("the destination answered HTTP %d", res.StatusCode)
	}
	return nil
}

// notifyDeployment reports the outcome without delaying the next deployment.
func (e *Engine) notifyDeployment(j job, live bool, reason string) {
	n, ok := e.Notification(context.Background())
	if !ok || (live && !n.Successes) {
		return
	}
	text := fmt.Sprintf("%s is live (deployment #%d)", j.name, j.id)
	if !live {
		text = fmt.Sprintf("%s failed to deploy (deployment #%d)\n%s", j.name, j.id, reason)
		var tail string
		err := e.DB.QueryRow(context.Background(), `SELECT COALESCE(string_agg(line, E'\n' ORDER BY id), '') FROM
			(SELECT id, line FROM logs WHERE deployment_id=$1 ORDER BY id DESC LIMIT 12) t`, j.id).Scan(&tail)
		if err == nil && tail != "" {
			text += "\n\nLast log lines:\n" + tail
		}
	}
	go func() {
		if err := Send(context.Background(), n.URL, text); err != nil {
			log.Printf("sending notification: %v", err)
		}
	}()
}
