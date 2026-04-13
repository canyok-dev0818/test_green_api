package main

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"path"
	"strings"
	"time"
)

//go:embed static/index.html
var indexHTML []byte

const defaultAPIURL = "https://api.green-api.com"

var appHandler = newMux()

func newMux() *http.ServeMux {
	mux := http.NewServeMux()
	mux.HandleFunc("/", handleIndex)
	mux.HandleFunc("/api/getSettings", corsPost(handleGetSettings))
	mux.HandleFunc("/api/getStateInstance", corsPost(handleGetStateInstance))
	mux.HandleFunc("/api/sendMessage", corsPost(handleSendMessage))
	mux.HandleFunc("/api/sendFileByUrl", corsPost(handleSendFileByUrl))
	return mux
}

// Handler is used by Vercel serverless runtime.
func Handler(w http.ResponseWriter, r *http.Request) {
	appHandler.ServeHTTP(w, r)
}

func main() {
	addr := ":8080"
	log.Printf("GREEN-API test UI: http://localhost%s/", addr)
	if err := http.ListenAndServe(addr, appHandler); err != nil {
		log.Fatal(err)
	}
}

func corsPost(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Methods", "POST, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type")
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		next(w, r)
	}
}

func handleIndex(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write(indexHTML)
}

type credsBody struct {
	IDInstance string `json:"idInstance"`
	APIToken   string `json:"apiTokenInstance"`
	APIURL     string `json:"apiUrl"`
}

func (c *credsBody) baseURL() string {
	if strings.TrimSpace(c.APIURL) != "" {
		return strings.TrimRight(strings.TrimSpace(c.APIURL), "/")
	}
	return defaultAPIURL
}

func (c *credsBody) validate() error {
	if strings.TrimSpace(c.IDInstance) == "" || strings.TrimSpace(c.APIToken) == "" {
		return fmt.Errorf("idInstance и apiTokenInstance обязательны")
	}
	return nil
}

func greenURL(base, idInstance, method, token string) string {
	return fmt.Sprintf("%s/waInstance%s/%s/%s",
		strings.TrimRight(base, "/"),
		url.PathEscape(strings.TrimSpace(idInstance)),
		method,
		url.PathEscape(strings.TrimSpace(token)),
	)
}

var httpClient = &http.Client{Timeout: 60 * time.Second}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func proxyGET(w http.ResponseWriter, urlStr string) {
	req, err := http.NewRequest(http.MethodGet, urlStr, nil)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	req.Header.Set("Accept", "application/json")

	resp, err := httpClient.Do(req)
	if err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": err.Error()})
		return
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(resp.StatusCode)
	_, _ = w.Write(body)
}

func proxyPOST(w http.ResponseWriter, urlStr string, payload any) {
	raw, err := json.Marshal(payload)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	req, err := http.NewRequest(http.MethodPost, urlStr, bytes.NewReader(raw))
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	req.Header.Set("Content-Type", "application/json; charset=utf-8")
	req.Header.Set("Accept", "application/json")

	resp, err := httpClient.Do(req)
	if err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": err.Error()})
		return
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(resp.StatusCode)
	_, _ = w.Write(body)
}

func handleGetSettings(w http.ResponseWriter, r *http.Request) {
	var b credsBody
	if err := json.NewDecoder(r.Body).Decode(&b); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "некорректный JSON"})
		return
	}
	if err := b.validate(); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	u := greenURL(b.baseURL(), b.IDInstance, "getSettings", b.APIToken)
	proxyGET(w, u)
}

func handleGetStateInstance(w http.ResponseWriter, r *http.Request) {
	var b credsBody
	if err := json.NewDecoder(r.Body).Decode(&b); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "некорректный JSON"})
		return
	}
	if err := b.validate(); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	u := greenURL(b.baseURL(), b.IDInstance, "getStateInstance", b.APIToken)
	proxyGET(w, u)
}

type sendMessageBody struct {
	credsBody
	Phone   string `json:"phone"`
	Message string `json:"message"`
}

func handleSendMessage(w http.ResponseWriter, r *http.Request) {
	var b sendMessageBody
	if err := json.NewDecoder(r.Body).Decode(&b); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "некорректный JSON"})
		return
	}
	if err := b.validate(); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	chatID, err := phoneToChatID(b.Phone)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	u := greenURL(b.baseURL(), b.IDInstance, "sendMessage", b.APIToken)
	payload := map[string]string{
		"chatId":  chatID,
		"message": b.Message,
	}
	proxyPOST(w, u, payload)
}

type sendFileBody struct {
	credsBody
	Phone   string `json:"phone"`
	URLFile string `json:"urlFile"`
}

func handleSendFileByUrl(w http.ResponseWriter, r *http.Request) {
	var b sendFileBody
	if err := json.NewDecoder(r.Body).Decode(&b); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "некорректный JSON"})
		return
	}
	if err := b.validate(); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	chatID, err := phoneToChatID(b.Phone)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	fileURL := strings.TrimSpace(b.URLFile)
	if fileURL == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "укажите url файла"})
		return
	}
	if err := validateFileURL(fileURL); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	fileName := fileNameFromURL(fileURL)
	u := greenURL(b.baseURL(), b.IDInstance, "sendFileByUrl", b.APIToken)
	payload := map[string]string{
		"chatId":   chatID,
		"urlFile":  fileURL,
		"fileName": fileName,
	}
	proxyPOST(w, u, payload)
}

func phoneToChatID(phone string) (string, error) {
	digits := onlyDigits(phone)
	if len(digits) < 10 {
		return "", fmt.Errorf("укажите номер в международном формате, например 77771234567")
	}
	return digits + "@c.us", nil
}

func onlyDigits(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r >= '0' && r <= '9' {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func fileNameFromURL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return "file.bin"
	}
	base := path.Base(u.Path)
	if base == "" || base == "." || base == "/" {
		return "file.bin"
	}
	return base
}

func validateFileURL(raw string) error {
	parsed, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return fmt.Errorf("некорректный url файла")
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return fmt.Errorf("url файла должен начинаться с http:// или https://")
	}
	if parsed.Host == "" {
		return fmt.Errorf("некорректный url файла")
	}

	req, err := http.NewRequest(http.MethodHead, parsed.String(), nil)
	if err != nil {
		return fmt.Errorf("некорректный url файла")
	}
	resp, err := httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("файл недоступен по указанному url")
	}
	if resp.StatusCode == http.StatusMethodNotAllowed || resp.StatusCode == http.StatusNotImplemented {
		resp.Body.Close()
		req, err = http.NewRequest(http.MethodGet, parsed.String(), nil)
		if err != nil {
			return fmt.Errorf("некорректный url файла")
		}
		req.Header.Set("Range", "bytes=0-0")
		resp, err = httpClient.Do(req)
		if err != nil {
			return fmt.Errorf("файл недоступен по указанному url")
		}
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("url файла вернул HTTP %d, укажите прямую ссылку на файл", resp.StatusCode)
	}

	contentType := strings.ToLower(strings.TrimSpace(resp.Header.Get("Content-Type")))
	if strings.Contains(contentType, "text/html") {
		return fmt.Errorf("url ведет на HTML-страницу, нужна прямая ссылка на файл")
	}
	return nil
}
