package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/AlexandrVIvanov/gigago"
)

type TextList struct {
	Texts []string `json:"texts"`
}

type EmbeddingResponse struct {
	Embeddings [][]float64 `json:"embeddings"`
}

type QdrantSearchRequest struct {
	Vector      []float64 `json:"vector"`
	Limit       int       `json:"limit"`
	WithPayload bool      `json:"with_payload"`
	VectorName  string    `json:"vector_name"`
}

type SearchResult struct {
	ID      int               `json:"id"`
	Score   float64           `json:"score"`
	Payload map[string]string `json:"payload"`
}

type QdrantSearchResponse struct {
	Result []SearchResult `json:"result"`
}

type SearchQuery struct {
	Query string `json:"query"`
}

type FinalResult struct {
	Query   string         `json:"query"`
	Results []SearchResult `json:"results"`
}

type SummarizeResult struct {
	FinalResult
	Description string `json:"description"`
}

var (
	httpClient       *http.Client
	gcClient         *gigago.Client
	gcModel          *gigago.GenerativeModel
	gcCtx            = context.Background()
	embeddingURL     string
	qdrantURL        string
	qdrantCollection string
	serverPort       string
	expectedAPIKey   string
)

func initConfig() error {
	embeddingURL = os.Getenv("EMBEDDING_SERVICE_URL")
	if embeddingURL == "" {
		return fmt.Errorf("EMBEDDING_SERVICE_URL environment variable is required")
	}

	qdrantURL = os.Getenv("QDRANT_URL")
	if qdrantURL == "" {
		return fmt.Errorf("QDRANT_URL environment variable is required")
	}

	qdrantCollection = os.Getenv("QDRANT_COLLECTION")
	if qdrantCollection == "" {
		return fmt.Errorf("QDRANT_COLLECTION environment variable is required")
	}

	apiKey := os.Getenv("GIGACHAT_API_KEY")
	if apiKey == "" {
		return fmt.Errorf("GIGACHAT_API_KEY environment variable is required")
	}

	expectedAPIKey = os.Getenv("SEARCH_API_KEY")

	serverPort = os.Getenv("SERVER_PORT")
	if serverPort == "" {
		serverPort = "8080"
	}
	if !strings.HasPrefix(serverPort, ":") {
		serverPort = ":" + serverPort
	}

	httpClient = &http.Client{Timeout: 10 * time.Second}

	var err error
	gcClient, err = gigago.NewClient(gcCtx, apiKey, gigago.WithCustomInsecureSkipVerify(true))
	if err != nil {
		return fmt.Errorf("failed to create GigaChat client: %w", err)
	}

	gcModel = gcClient.GenerativeModel("GigaChat")
	gcModel.Temperature = 0.7
	gcModel.SystemInstruction = "Be concise and to the point"

	return nil
}

func apiKeyMiddleware(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if expectedAPIKey != "" {
			clientKey := r.Header.Get("X-API-Key")
			if clientKey != expectedAPIKey {
				http.Error(w, "Invalid API Key", http.StatusUnauthorized)
				return
			}
		}
		next(w, r)
	}
}

func corsMiddleware(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Methods", "POST, GET, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type, X-API-Key")

		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusOK)
			return
		}
		next(w, r)
	}
}

func getEmbedding(query string) ([]float64, error) {
	body := TextList{Texts: []string{query}}
	bodyBytes, _ := json.Marshal(body)

	resp, err := httpClient.Post(embeddingURL, "application/json", bytes.NewReader(bodyBytes))
	if err != nil {
		return nil, fmt.Errorf("embedding service request failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("embedding service returned status %d", resp.StatusCode)
	}

	var embedResp EmbeddingResponse
	if err := json.NewDecoder(resp.Body).Decode(&embedResp); err != nil {
		return nil, fmt.Errorf("failed to decode embedding response: %w", err)
	}

	if len(embedResp.Embeddings) == 0 || len(embedResp.Embeddings[0]) == 0 {
		return nil, fmt.Errorf("empty embedding received")
	}

	return embedResp.Embeddings[0], nil
}

func searchQdrant(vector []float64) ([]SearchResult, error) {
	url := fmt.Sprintf("%s/collections/%s/points/search", qdrantURL, qdrantCollection)

	reqBody := QdrantSearchRequest{
		Vector:      vector,
		Limit:       5,
		WithPayload: true,
		VectorName:  "vector",
	}

	bodyBytes, _ := json.Marshal(reqBody)

	resp, err := httpClient.Post(url, "application/json", bytes.NewReader(bodyBytes))
	if err != nil {
		return nil, fmt.Errorf("qdrant request failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("qdrant returned status %d", resp.StatusCode)
	}

	var qdrantResp QdrantSearchResponse
	if err := json.NewDecoder(resp.Body).Decode(&qdrantResp); err != nil {
		return nil, fmt.Errorf("failed to decode qdrant response: %w", err)
	}

	return qdrantResp.Result, nil
}

func buildPrompt(query string, texts []string) string {
	joined := strings.Join(texts, "\n---\n")
	return fmt.Sprintf(`Ты - часть базы знаний.

Запрос пользователя: "%s"

На основе запроса пользователя и следующих текстов дай краткий, точный и релевантный ответ.
Отвечай именно на вопрос пользователя, используя информацию из текстов.
Можешь использовать неопасную html разметку, не используй \n.

Тексты из базы знаний:
%s`, query, joined)
}

func summarize(query string, texts []string) (string, error) {
	message := gigago.Message{
		Role:    gigago.RoleUser,
		Content: buildPrompt(query, texts),
	}

	resp, err := gcModel.Generate(gcCtx, []gigago.Message{message})
	if err != nil {
		return "", fmt.Errorf("gigachat generation failed: %w", err)
	}

	return resp.Choices[0].Message.Content, nil
}

func rootHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	fmt.Fprintln(w, "Сервис Семантического Поиска запущен!")
	fmt.Fprintln(w, "Используйте POST /search или /sum для выполнения запросов.")
}

func searchHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")

	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	var req SearchQuery
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "Invalid JSON", http.StatusBadRequest)
		return
	}

	if strings.TrimSpace(req.Query) == "" {
		http.Error(w, "Field 'query' is required", http.StatusBadRequest)
		return
	}

	embedding, err := getEmbedding(req.Query)
	if err != nil {
		log.Printf("Embedding error: %v", err)
		http.Error(w, "Failed to get embedding", http.StatusBadGateway)
		return
	}

	results, err := searchQdrant(embedding)
	if err != nil {
		log.Printf("Qdrant search error: %v", err)
		http.Error(w, "Search failed", http.StatusBadGateway)
		return
	}

	response := FinalResult{
		Query:   req.Query,
		Results: results,
	}

	json.NewEncoder(w).Encode(response)
}

func summarizeHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")

	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	var req SearchQuery
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "Invalid JSON", http.StatusBadRequest)
		return
	}

	if strings.TrimSpace(req.Query) == "" {
		http.Error(w, "Field 'query' is required", http.StatusBadRequest)
		return
	}

	embedding, err := getEmbedding(req.Query)
	if err != nil {
		log.Printf("Embedding error: %v", err)
		http.Error(w, "Failed to get embedding", http.StatusBadGateway)
		return
	}

	results, err := searchQdrant(embedding)
	if err != nil {
		log.Printf("Qdrant search error: %v", err)
		http.Error(w, "Search failed", http.StatusBadGateway)
		return
	}

	var texts []string
	for _, res := range results {
		if text, ok := res.Payload["full_text_with_html"]; ok {
			texts = append(texts, text)
		}
	}

	description, err := summarize(req.Query, texts)
	if err != nil {
		log.Printf("Summarization error: %v", err)
		http.Error(w, "Summarization failed", http.StatusInternalServerError)
		return
	}

	response := SummarizeResult{
		FinalResult: FinalResult{
			Query:   req.Query,
			Results: results,
		},
		Description: description,
	}

	json.NewEncoder(w).Encode(response)
}

func main() {
	if err := initConfig(); err != nil {
		log.Fatalf("Configuration error: %v", err)
	}

	protectedHandler := apiKeyMiddleware(http.HandlerFunc(nil))

	http.HandleFunc("/", corsMiddleware(rootHandler))
	http.HandleFunc("/search", corsMiddleware(apiKeyMiddleware(searchHandler)))
	http.HandleFunc("/sum", corsMiddleware(apiKeyMiddleware(summarizeHandler)))

	log.Printf("Server starting on %s", serverPort)
	if err := http.ListenAndServe(serverPort, nil); err != nil {
		log.Fatalf("Server failed: %v", err)
	}
}
