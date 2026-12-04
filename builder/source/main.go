package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"html"
	"io"
	"net/http"
	"os"
	"sort"
	"strings"
	"time"
)

var defaultConfigPath = "/etc/deadlock/config.conf"

type Config struct {
	ForgejoURL   string
	ForgejoToken string
	OrgName      string
	TGBotToken   string
	TGChatID     string
	TimezoneName string
}

type User struct {
	Login string `json:"login"`
}

type UserSearchResponse struct {
	Data []User `json:"data"`
}

type Repo struct {
	FullName string `json:"full_name"`
}

type Issue struct {
	Number     int        `json:"number"`
	Title      string     `json:"title"`
	HTMLURL    string     `json:"html_url"`
	DueDate    *time.Time `json:"due_date"`
	Assignees  []User     `json:"assignees"`
	Repository Repo       `json:"repository"`
}

type OverdueItem struct {
	Number       int
	Title        string
	URL          string
	Repo         string
	DueFormatted string
	LateDays     int
}

func loadConfig(path string) (Config, error) {
	file, err := os.Open(path)
	if err != nil {
		return Config{}, fmt.Errorf("gagal membuka config %s: %w", path, err)
	}
	defer file.Close()

	kv := make(map[string]string)
	scanner := bufio.NewScanner(file)
	lineNum := 0

	for scanner.Scan() {
		lineNum++
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}

		parts := strings.SplitN(line, "=", 2)
		if len(parts) != 2 {
			return Config{}, fmt.Errorf("format tidak valid pada %s baris %d", path, lineNum)
		}

		key := strings.TrimSpace(parts[0])
		val := strings.TrimSpace(parts[1])
		val = strings.Trim(val, `"'`)
		kv[key] = val
	}

	if err := scanner.Err(); err != nil {
		return Config{}, fmt.Errorf("gagal membaca config %s: %w", path, err)
	}

	cfg := Config{
		ForgejoURL:   strings.TrimRight(kv["FORGEJO_URL"], "/"),
		ForgejoToken: strings.TrimSpace(kv["FORGEJO_TOKEN"]),
		OrgName:      strings.TrimSpace(kv["ORG_NAME"]),
		TGBotToken:   strings.TrimSpace(kv["TG_BOT_TOKEN"]),
		TGChatID:     strings.TrimSpace(kv["TG_CHAT_ID"]),
		TimezoneName: strings.TrimSpace(kv["TIMEZONE"]),
	}

	if cfg.TimezoneName == "" {
		cfg.TimezoneName = "Asia/Jakarta"
	}

	if cfg.ForgejoURL == "" || cfg.ForgejoToken == "" || cfg.TGBotToken == "" || cfg.TGChatID == "" {
		return Config{}, fmt.Errorf("konfigurasi wajib belum lengkap di %s", path)
	}

	return cfg, nil
}

func doGet(client *http.Client, cfg Config, endpoint string) ([]byte, error) {
	req, err := http.NewRequest(http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "token "+cfg.ForgejoToken)
	req.Header.Set("Accept", "application/json")

	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}

	body, readErr := io.ReadAll(resp.Body)
	resp.Body.Close()
	if readErr != nil {
		return nil, readErr
	}

	if resp.StatusCode >= http.StatusBadRequest {
		return nil, fmt.Errorf("HTTP %d pada %s: %s", resp.StatusCode, endpoint, string(body))
	}

	return body, nil
}

func fetchAllUsers(client *http.Client, cfg Config) ([]string, error) {
	seen := make(map[string]struct{})
	var usernames []string
	page := 1
	const limit = 50

	for {
		endpoint := fmt.Sprintf(
			"%s/api/v1/users/search?page=%d&limit=%d",
			cfg.ForgejoURL, page, limit,
		)

		body, err := doGet(client, cfg, endpoint)
		if err != nil {
			return nil, err
		}

		var result UserSearchResponse
		if err := json.Unmarshal(body, &result); err != nil {
			return nil, err
		}

		if len(result.Data) == 0 {
			break
		}

		for _, u := range result.Data {
			login := strings.TrimSpace(u.Login)
			if login == "" {
				continue
			}
			if _, exists := seen[login]; !exists {
				seen[login] = struct{}{}
				usernames = append(usernames, login)
			}
		}

		if len(result.Data) < limit {
			break
		}
		page++
	}

	return usernames, nil
}

func fetchOpenIssues(client *http.Client, cfg Config) ([]Issue, error) {
	var allIssues []Issue
	page := 1
	const limit = 50

	for {
		endpoint := fmt.Sprintf(
			"%s/api/v1/repos/issues/search?state=open&page=%d&limit=%d",
			cfg.ForgejoURL, page, limit,
		)

		body, err := doGet(client, cfg, endpoint)
		if err != nil {
			return nil, err
		}

		var batch []Issue
		if err := json.Unmarshal(body, &batch); err != nil {
			return nil, err
		}

		if len(batch) == 0 {
			break
		}

		allIssues = append(allIssues, batch...)
		if len(batch) < limit {
			break
		}
		page++
	}

	return allIssues, nil
}

func matchesConfiguredOrg(issue Issue, targetOrg string) bool {
	org := strings.TrimSpace(targetOrg)
	if org == "" {
		return true
	}

	repoFull := strings.TrimSpace(issue.Repository.FullName)
	parts := strings.SplitN(repoFull, "/", 2)
	if len(parts) < 2 {
		return false
	}

	return strings.EqualFold(strings.TrimSpace(parts[0]), org)
}

func filterIssuesByOrg(issues []Issue, targetOrg string) []Issue {
	if strings.TrimSpace(targetOrg) == "" {
		return issues
	}

	filtered := make([]Issue, 0, len(issues))
	for _, issue := range issues {
		if matchesConfiguredOrg(issue, targetOrg) {
			filtered = append(filtered, issue)
		}
	}
	return filtered
}

func groupOverdueByAllUsers(allUsers []string, issues []Issue, loc *time.Location) map[string][]OverdueItem {
	now := time.Now().In(loc)
	byUser := make(map[string][]OverdueItem, len(allUsers))

	for _, username := range allUsers {
		byUser[username] = []OverdueItem{}
	}

	for _, issue := range issues {
		if issue.DueDate == nil {
			continue
		}

		dueLocal := issue.DueDate.In(loc)
		if !dueLocal.Before(now) {
			continue
		}

		lateDays := int(now.Sub(dueLocal).Hours() / 24)
		if lateDays < 1 {
			lateDays = 1
		}

		repoName := issue.Repository.FullName
		if repoName == "" {
			repoName = "unknown/repo"
		}

		item := OverdueItem{
			Number:       issue.Number,
			Title:        issue.Title,
			URL:          issue.HTMLURL,
			Repo:         repoName,
			DueFormatted: dueLocal.Format("02 Jan 2006 15:04"),
			LateDays:     lateDays,
		}

		if len(issue.Assignees) == 0 {
			byUser["Unassigned"] = append(byUser["Unassigned"], item)
			continue
		}

		for _, assignee := range issue.Assignees {
			login := strings.TrimSpace(assignee.Login)
			if login == "" {
				login = "unknown"
			}
			byUser[login] = append(byUser[login], item)
		}
	}

	return byUser
}

func buildUserOverdueMessage(username string, items []OverdueItem, nowStr string) string {
	var sb strings.Builder
	escapedUser := html.EscapeString(username)

	sb.WriteString(fmt.Sprintf("⚠️ <b>@%s</b> (%d overdue)\n", escapedUser, len(items)))
	sb.WriteString(fmt.Sprintf("<i>Per %s</i>\n\n", nowStr))

	for _, item := range items {
		sb.WriteString(fmt.Sprintf(
			"• <a href=\"%s\">[%s#%d]</a> %s\n",
			html.EscapeString(item.URL),
			html.EscapeString(item.Repo),
			item.Number,
			html.EscapeString(item.Title),
		))
		sb.WriteString(fmt.Sprintf(
			"   └ Due: <code>%s</code> (Telat %d hari)\n",
			html.EscapeString(item.DueFormatted),
			item.LateDays,
		))
	}

	return strings.TrimRight(sb.String(), "\n")
}

func sendTelegramMessage(client *http.Client, cfg Config, tgURL, text string) error {
	runes := []rune(text)
	const maxRunes = 3800

	for start := 0; start < len(runes); start += maxRunes {
		end := start + maxRunes
		if end > len(runes) {
			end = len(runes)
		}

		payload := map[string]any{
			"chat_id":                  cfg.TGChatID,
			"text":                     string(runes[start:end]),
			"parse_mode":               "HTML",
			"disable_web_page_preview": true,
		}

		rawBody, err := json.Marshal(payload)
		if err != nil {
			return err
		}

		req, err := http.NewRequest(http.MethodPost, tgURL, bytes.NewReader(rawBody))
		if err != nil {
			return err
		}
		req.Header.Set("Content-Type", "application/json")

		resp, err := client.Do(req)
		if err != nil {
			return err
		}

		respBody, readErr := io.ReadAll(resp.Body)
		resp.Body.Close()
		if readErr != nil {
			return readErr
		}

		if resp.StatusCode >= http.StatusBadRequest {
			return fmt.Errorf("Telegram HTTP %d: %s", resp.StatusCode, string(respBody))
		}
	}

	return nil
}

func sendPerUserOverdueReports(client *http.Client, cfg Config, byUser map[string][]OverdueItem, loc *time.Location) error {
	if len(byUser) == 0 {
		return nil
	}

	usernames := make([]string, 0, len(byUser))
	for u := range byUser {
		usernames = append(usernames, u)
	}
	sort.Strings(usernames)

	nowStr := time.Now().In(loc).Format("02 Jan 2006 15:04")
	tgURL := fmt.Sprintf("https://api.telegram.org/bot%s/sendMessage", cfg.TGBotToken)

	sentCount := 0
	for _, username := range usernames {
		items := byUser[username]
		if len(items) == 0 {
			continue
		}

		if sentCount > 0 {
			time.Sleep(250 * time.Millisecond)
		}

		msg := buildUserOverdueMessage(username, items, nowStr)
		if err := sendTelegramMessage(client, cfg, tgURL, msg); err != nil {
			return fmt.Errorf("gagal kirim laporan untuk user %s: %w", username, err)
		}
		sentCount++
	}

	return nil
}

func resolveConfigPath() string {
	for i := 1; i < len(os.Args); i++ {
		arg := strings.TrimSpace(os.Args[i])
		if arg == "" {
			continue
		}
		if (arg == "--config" || arg == "-c") && i+1 < len(os.Args) {
			if next := strings.TrimSpace(os.Args[i+1]); next != "" {
				return next
			}
		}
		if strings.HasPrefix(arg, "--config=") {
			if val := strings.TrimSpace(strings.TrimPrefix(arg, "--config=")); val != "" {
				return val
			}
		}
		if !strings.HasPrefix(arg, "-") {
			return arg
		}
	}
	return defaultConfigPath
}

func run() error {
	cfg, err := loadConfig(resolveConfigPath())
	if err != nil {
		return err
	}

	loc, err := time.LoadLocation(cfg.TimezoneName)
	if err != nil {
		return err
	}

	client := &http.Client{Timeout: 15 * time.Second}

	allUsers, err := fetchAllUsers(client, cfg)
	if err != nil {
		return err
	}

	issues, err := fetchOpenIssues(client, cfg)
	if err != nil {
		return err
	}

	issues = filterIssuesByOrg(issues, cfg.OrgName)
	byUser := groupOverdueByAllUsers(allUsers, issues, loc)
	return sendPerUserOverdueReports(client, cfg, byUser, loc)
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "[ERROR]", err)
		os.Exit(1)
	}
}
