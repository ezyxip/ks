package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/spinner"
	"github.com/charmbracelet/bubbles/textarea"
	"github.com/charmbracelet/bubbles/viewport"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/spf13/cobra"
)

// ═══════════════════════════════════════════════════════════════════════════════
// КОНФИГУРАЦИЯ И СТИЛИ
// ═══════════════════════════════════════════════════════════════════════════════

var (
	serverURL    string
	outputFormat string
	timeout      int
)

// Цветовая палитра
var (
	primaryColor   = lipgloss.Color("#7C3AED") // Фиолетовый
	secondaryColor = lipgloss.Color("#06B6D4") // Голубой
	successColor   = lipgloss.Color("#10B981") // Зелёный
	warningColor   = lipgloss.Color("#F59E0B") // Жёлтый
	errorColor     = lipgloss.Color("#EF4444") // Красный
	mutedColor     = lipgloss.Color("#6B7280") // Серый
	textColor      = lipgloss.Color("#F9FAFB") // Белый
)

// Стили
var (
	titleStyle = lipgloss.NewStyle().
			Bold(true).
			Foreground(primaryColor).
			MarginBottom(1)

	subtitleStyle = lipgloss.NewStyle().
			Foreground(secondaryColor).
			Italic(true)

	boxStyle = lipgloss.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(primaryColor).
			Padding(1, 2)

	resultBoxStyle = lipgloss.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(secondaryColor).
			Padding(1, 2).
			MarginTop(1)

	scoreStyle = lipgloss.NewStyle().
			Bold(true).
			Foreground(successColor)

	queryStyle = lipgloss.NewStyle().
			Bold(true).
			Foreground(warningColor)

	errorStyle = lipgloss.NewStyle().
			Bold(true).
			Foreground(errorColor)

	successStyle = lipgloss.NewStyle().
			Bold(true).
			Foreground(successColor)

	mutedStyle = lipgloss.NewStyle().
			Foreground(mutedColor)

	headerStyle = lipgloss.NewStyle().
			Bold(true).
			Foreground(textColor).
			Background(primaryColor).
			Padding(0, 2)

	summaryStyle = lipgloss.NewStyle().
			Border(lipgloss.DoubleBorder()).
			BorderForeground(successColor).
			Padding(1, 2).
			MarginTop(1)
)

// ═══════════════════════════════════════════════════════════════════════════════
// СТРУКТУРЫ ДАННЫХ
// ═══════════════════════════════════════════════════════════════════════════════

type SearchQuery struct {
	Query string `json:"query"`
}

type SearchResult struct {
	ID      int               `json:"id"`
	Score   float64           `json:"score"`
	Payload map[string]string `json:"payload"`
}

type FinalResult struct {
	Query   string         `json:"query"`
	Results []SearchResult `json:"results"`
}

type SummarizeResult struct {
	FinalResult
	Description string `json:"description"`
}

type HealthResponse struct {
	Status  string `json:"status"`
	Message string `json:"message"`
}

// ═══════════════════════════════════════════════════════════════════════════════
// HTTP КЛИЕНТ
// ═══════════════════════════════════════════════════════════════════════════════

type Client struct {
	baseURL    string
	httpClient *http.Client
}

func NewClient(baseURL string, timeoutSec int) *Client {
	return &Client{
		baseURL: strings.TrimSuffix(baseURL, "/"),
		httpClient: &http.Client{
			Timeout: time.Duration(timeoutSec) * time.Second,
		},
	}
}

func (c *Client) Health() error {
	resp, err := c.httpClient.Get(c.baseURL + "/")
	if err != nil {
		return fmt.Errorf("не удалось подключиться к серверу: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("сервер вернул статус: %d", resp.StatusCode)
	}
	return nil
}

func (c *Client) Search(query string) (*FinalResult, time.Duration, error) {
	start := time.Now()

	body, _ := json.Marshal(SearchQuery{Query: query})
	resp, err := c.httpClient.Post(c.baseURL+"/search", "application/json", bytes.NewReader(body))
	if err != nil {
		return nil, 0, fmt.Errorf("ошибка запроса: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		bodyBytes, _ := io.ReadAll(resp.Body)
		return nil, 0, fmt.Errorf("ошибка сервера (%d): %s", resp.StatusCode, string(bodyBytes))
	}

	var result FinalResult
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return nil, 0, fmt.Errorf("ошибка декодирования ответа: %w", err)
	}

	return &result, time.Since(start), nil
}

func (c *Client) Summarize(query string) (*SummarizeResult, time.Duration, error) {
	start := time.Now()

	body, _ := json.Marshal(SearchQuery{Query: query})
	resp, err := c.httpClient.Post(c.baseURL+"/sum", "application/json", bytes.NewReader(body))
	if err != nil {
		return nil, 0, fmt.Errorf("ошибка запроса: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		bodyBytes, _ := io.ReadAll(resp.Body)
		return nil, 0, fmt.Errorf("ошибка сервера (%d): %s", resp.StatusCode, string(bodyBytes))
	}

	var result SummarizeResult
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return nil, 0, fmt.Errorf("ошибка декодирования ответа: %w", err)
	}

	return &result, time.Since(start), nil
}

// ═══════════════════════════════════════════════════════════════════════════════
// ФОРМАТИРОВАНИЕ ВЫВОДА
// ═══════════════════════════════════════════════════════════════════════════════

func printBanner() {
	banner := `
   ____                            _   _      ____                      _     
  / ___|  ___ _ __ ___   __ _ _ __| |_(_) ___|  _ \ ___  __ _ _ __ ___| |__  
  \___ \ / _ \ '_ ' _ \ / _' | '__| __| |/ __| |_) / _ \/ _' | '__/ __| '_ \ 
   ___) |  __/ | | | | | (_| | |  | |_| | (__|  _ <  __/ (_| | | | (__| | | |
  |____/ \___|_| |_| |_|\__,_|_|   \__|_|\___|_| \_\___|\__,_|_|  \___|_| |_|
                                                                              `
	fmt.Println(lipgloss.NewStyle().Foreground(primaryColor).Render(banner))
	fmt.Println(subtitleStyle.Render("  Консольный клиент для семантического поиска v1.0.0"))
	fmt.Println()
}

func formatResults(results []SearchResult) string {
	if len(results) == 0 {
		return mutedStyle.Render("Результаты не найдены")
	}

	var sb strings.Builder

	for i, r := range results {
		// Заголовок результата
		header := fmt.Sprintf("📄 Результат #%d", i+1)
		sb.WriteString(headerStyle.Render(header))
		sb.WriteString("\n\n")

		// Score
		scoreBar := renderScoreBar(r.Score)
		sb.WriteString(fmt.Sprintf("  %s %s %.4f\n",
			mutedStyle.Render("Score:"),
			scoreBar,
			r.Score,
		))

		// ID
		sb.WriteString(fmt.Sprintf("  %s %d\n",
			mutedStyle.Render("ID:"),
			r.ID,
		))

		// Текст
		if text, ok := r.Payload["text"]; ok && text != "" {
			// Обрезаем длинный текст
			displayText := truncateText(text, 300)
			sb.WriteString(fmt.Sprintf("\n  %s\n  %s\n",
				mutedStyle.Render("Текст:"),
				wrapText(displayText, 70, "  "),
			))
		}

		// Полный текст с HTML (если есть)
		if fullText, ok := r.Payload["full_text_with_html"]; ok && fullText != "" {
			displayText := stripHTML(truncateText(fullText, 200))
			sb.WriteString(fmt.Sprintf("\n  %s\n  %s\n",
				mutedStyle.Render("Превью:"),
				wrapText(displayText, 70, "  "),
			))
		}

		if i < len(results)-1 {
			sb.WriteString("\n" + mutedStyle.Render(strings.Repeat("─", 60)) + "\n\n")
		}
	}

	return resultBoxStyle.Render(sb.String())
}

func renderScoreBar(score float64) string {
	width := 20
	filled := int(score * float64(width))
	if filled > width {
		filled = width
	}

	bar := strings.Repeat("█", filled) + strings.Repeat("░", width-filled)

	var color lipgloss.Color
	switch {
	case score >= 0.8:
		color = successColor
	case score >= 0.5:
		color = warningColor
	default:
		color = errorColor
	}

	return lipgloss.NewStyle().Foreground(color).Render(bar)
}

func formatSummary(description string) string {
	header := "🤖 Ответ AI"
	content := fmt.Sprintf("%s\n\n%s",
		headerStyle.Render(header),
		description,
	)
	return summaryStyle.Render(content)
}

func truncateText(s string, maxLen int) string {
	if len(s) <= maxLen {
		return s
	}
	return s[:maxLen] + "..."
}

func wrapText(s string, width int, indent string) string {
	words := strings.Fields(s)
	if len(words) == 0 {
		return ""
	}

	var lines []string
	currentLine := words[0]

	for _, word := range words[1:] {
		if len(currentLine)+1+len(word) <= width {
			currentLine += " " + word
		} else {
			lines = append(lines, currentLine)
			currentLine = word
		}
	}
	lines = append(lines, currentLine)

	return strings.Join(lines, "\n"+indent)
}

func stripHTML(s string) string {
	// Простое удаление HTML тегов
	var result strings.Builder
	inTag := false
	for _, r := range s {
		if r == '<' {
			inTag = true
			continue
		}
		if r == '>' {
			inTag = false
			continue
		}
		if !inTag {
			result.WriteRune(r)
		}
	}
	return result.String()
}

// ═══════════════════════════════════════════════════════════════════════════════
// ИНТЕРАКТИВНЫЙ РЕЖИМ (Bubble Tea)
// ═══════════════════════════════════════════════════════════════════════════════

type interactiveModel struct {
	client     *Client
	textarea   textarea.Model
	viewport   viewport.Model
	spinner    spinner.Model
	loading    bool
	err        error
	results    string
	mode       string // "search" или "sum"
	ready      bool
	width      int
	height     int
	history    []string
	historyIdx int
}

type searchDoneMsg struct {
	results  string
	duration time.Duration
	err      error
}

func initialInteractiveModel(client *Client) interactiveModel {
	ta := textarea.New()
	ta.Placeholder = "Введите поисковый запрос..."
	ta.Focus()
	ta.CharLimit = 500
	ta.SetHeight(3)
	ta.SetWidth(80)

	sp := spinner.New()
	sp.Spinner = spinner.Dot
	sp.Style = lipgloss.NewStyle().Foreground(primaryColor)

	return interactiveModel{
		client:   client,
		textarea: ta,
		spinner:  sp,
		mode:     "sum",
		history:  make([]string, 0),
	}
}

func (m interactiveModel) Init() tea.Cmd {
	return tea.Batch(textarea.Blink, m.spinner.Tick)
}

func (m interactiveModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	var cmds []tea.Cmd

	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
		m.textarea.SetWidth(msg.Width - 4)
		if !m.ready {
			m.viewport = viewport.New(msg.Width-4, msg.Height-12)
			m.viewport.SetContent(m.getWelcomeMessage())
			m.ready = true
		} else {
			m.viewport.Width = msg.Width - 4
			m.viewport.Height = msg.Height - 12
		}

	case tea.KeyMsg:
		switch msg.String() {
		case "ctrl+c", "esc":
			return m, tea.Quit

		case "ctrl+s":
			// Переключение режима
			if m.mode == "search" {
				m.mode = "sum"
			} else {
				m.mode = "search"
			}
			return m, nil

		case "enter":
			if m.loading {
				return m, nil
			}
			query := strings.TrimSpace(m.textarea.Value())
			if query == "" {
				return m, nil
			}

			m.loading = true
			m.history = append(m.history, query)
			m.historyIdx = len(m.history)
			m.textarea.Reset()

			return m, m.doSearch(query)

		case "up":
			if len(m.history) > 0 && m.historyIdx > 0 {
				m.historyIdx--
				m.textarea.SetValue(m.history[m.historyIdx])
			}
			return m, nil

		case "down":
			if m.historyIdx < len(m.history)-1 {
				m.historyIdx++
				m.textarea.SetValue(m.history[m.historyIdx])
			} else if m.historyIdx == len(m.history)-1 {
				m.historyIdx++
				m.textarea.Reset()
			}
			return m, nil
		}

	case searchDoneMsg:
		m.loading = false
		if msg.err != nil {
			m.err = msg.err
			m.viewport.SetContent(errorStyle.Render("❌ Ошибка: " + msg.err.Error()))
		} else {
			m.results = msg.results
			footer := mutedStyle.Render(fmt.Sprintf("\n⏱️  Время выполнения: %s", msg.duration.Round(time.Millisecond)))
			m.viewport.SetContent(msg.results + footer)
		}
		m.viewport.GotoTop()
		return m, nil

	case spinner.TickMsg:
		var cmd tea.Cmd
		m.spinner, cmd = m.spinner.Update(msg)
		cmds = append(cmds, cmd)
	}

	if !m.loading {
		var cmd tea.Cmd
		m.textarea, cmd = m.textarea.Update(msg)
		cmds = append(cmds, cmd)
	}

	var cmd tea.Cmd
	m.viewport, cmd = m.viewport.Update(msg)
	cmds = append(cmds, cmd)

	return m, tea.Batch(cmds...)
}

func (m interactiveModel) doSearch(query string) tea.Cmd {
	return func() tea.Msg {
		if m.mode == "sum" {
			result, duration, err := m.client.Summarize(query)
			if err != nil {
				return searchDoneMsg{err: err}
			}

			output := titleStyle.Render("🔍 Запрос: ") + queryStyle.Render(query) + "\n\n"
			output += formatSummary(result.Description) + "\n\n"
			output += titleStyle.Render(fmt.Sprintf("📚 Найдено документов: %d", len(result.Results))) + "\n"
			output += formatResults(result.Results)

			return searchDoneMsg{results: output, duration: duration}
		}

		result, duration, err := m.client.Search(query)
		if err != nil {
			return searchDoneMsg{err: err}
		}

		output := titleStyle.Render("🔍 Запрос: ") + queryStyle.Render(query) + "\n\n"
		output += titleStyle.Render(fmt.Sprintf("📚 Найдено документов: %d", len(result.Results))) + "\n"
		output += formatResults(result.Results)

		return searchDoneMsg{results: output, duration: duration}
	}
}

func (m interactiveModel) getWelcomeMessage() string {
	return boxStyle.Render(`
🚀 Добро пожаловать в Semantic Search CLI!

📖 Как использовать:
   • Введите запрос и нажмите Enter для поиска
   • Ctrl+S — переключить режим (поиск/суммаризация)
   • ↑/↓ — навигация по истории запросов
   • Ctrl+C или Esc — выход

💡 Подсказки:
   • Формулируйте запросы естественным языком
   • Режим суммаризации даёт краткий ответ от AI
`)
}

func (m interactiveModel) View() string {
	if !m.ready {
		return "Инициализация..."
	}

	var sb strings.Builder

	// Заголовок
	modeIndicator := "🔎 Поиск"
	if m.mode == "sum" {
		modeIndicator = "🤖 Суммаризация"
	}

	header := lipgloss.JoinHorizontal(
		lipgloss.Center,
		headerStyle.Render(" Semantic Search CLI "),
		"  ",
		lipgloss.NewStyle().
			Background(secondaryColor).
			Foreground(textColor).
			Padding(0, 1).
			Render(modeIndicator),
	)
	sb.WriteString(header)
	sb.WriteString("\n\n")

	// Viewport с результатами
	sb.WriteString(m.viewport.View())
	sb.WriteString("\n\n")

	// Индикатор загрузки или поле ввода
	if m.loading {
		sb.WriteString(m.spinner.View())
		sb.WriteString(" Выполняется поиск...")
	} else {
		sb.WriteString(m.textarea.View())
	}
	sb.WriteString("\n")

	// Подсказки
	hints := mutedStyle.Render("Enter: отправить • Ctrl+S: режим • ↑↓: история • Esc: выход")
	sb.WriteString(hints)

	return sb.String()
}

// ═══════════════════════════════════════════════════════════════════════════════
// КОМАНДЫ CLI
// ═══════════════════════════════════════════════════════════════════════════════

func runWithSpinner(message string, fn func() error) error {
	done := make(chan bool)
	var err error

	go func() {
		err = fn()
		done <- true
	}()

	frames := []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"}
	i := 0

	ticker := time.NewTicker(80 * time.Millisecond)
	defer ticker.Stop()

	for {
		select {
		case <-done:
			fmt.Print("\r" + strings.Repeat(" ", len(message)+4) + "\r")
			return err
		case <-ticker.C:
			fmt.Printf("\r%s %s",
				lipgloss.NewStyle().Foreground(primaryColor).Render(frames[i%len(frames)]),
				message,
			)
			i++
		}
	}
}

var rootCmd = &cobra.Command{
	Use:   "semantic-cli",
	Short: "CLI клиент для сервиса семантического поиска",
	Long: `Semantic Search CLI — мощный консольный клиент 
для взаимодействия с сервисом семантического поиска.

Поддерживает поиск по векторной базе знаний,
суммаризацию результатов с помощью AI и интерактивный режим.`,
	PersistentPreRun: func(cmd *cobra.Command, args []string) {
		if cmd.Name() != "help" && cmd.Name() != "completion" {
			printBanner()
		}
	},
}

var healthCmd = &cobra.Command{
	Use:   "health",
	Short: "Проверка доступности сервера",
	Run: func(cmd *cobra.Command, args []string) {
		client := NewClient(serverURL, timeout)

		var err error
		spinErr := runWithSpinner("Проверка подключения...", func() error {
			err = client.Health()
			return nil
		})
		if spinErr != nil {
			err = spinErr
		}

		if err != nil {
			fmt.Println(errorStyle.Render("❌ Сервер недоступен: " + err.Error()))
			os.Exit(1)
		}

		fmt.Println(successStyle.Render("✅ Сервер работает!"))
		fmt.Println(mutedStyle.Render("   Адрес: " + serverURL))
	},
}

var searchCmd = &cobra.Command{
	Use:   "search [запрос]",
	Short: "Выполнить семантический поиск",
	Args:  cobra.MinimumNArgs(1),
	Run: func(cmd *cobra.Command, args []string) {
		query := strings.Join(args, " ")
		client := NewClient(serverURL, timeout)

		var result *FinalResult
		var duration time.Duration
		var err error

		spinErr := runWithSpinner("Поиск...", func() error {
			result, duration, err = client.Search(query)
			return err
		})

		if spinErr != nil || err != nil {
			if err == nil {
				err = spinErr
			}
			fmt.Println(errorStyle.Render("❌ Ошибка: " + err.Error()))
			os.Exit(1)
		}

		if outputFormat == "json" {
			enc := json.NewEncoder(os.Stdout)
			enc.SetIndent("", "  ")
			enc.Encode(result)
			return
		}

		fmt.Println(titleStyle.Render("🔍 Запрос: ") + queryStyle.Render(query))
		fmt.Println(mutedStyle.Render(fmt.Sprintf("⏱️  Время: %s", duration.Round(time.Millisecond))))
		fmt.Println()
		fmt.Println(titleStyle.Render(fmt.Sprintf("📚 Найдено результатов: %d", len(result.Results))))
		fmt.Println(formatResults(result.Results))
	},
}

var sumCmd = &cobra.Command{
	Use:     "summarize [запрос]",
	Aliases: []string{"sum", "s"},
	Short:   "Поиск с AI-суммаризацией результатов",
	Args:    cobra.MinimumNArgs(1),
	Run: func(cmd *cobra.Command, args []string) {
		query := strings.Join(args, " ")
		client := NewClient(serverURL, timeout)

		var result *SummarizeResult
		var duration time.Duration
		var err error

		spinErr := runWithSpinner("Поиск и суммаризация...", func() error {
			result, duration, err = client.Summarize(query)
			return err
		})

		if spinErr != nil || err != nil {
			if err == nil {
				err = spinErr
			}
			fmt.Println(errorStyle.Render("❌ Ошибка: " + err.Error()))
			os.Exit(1)
		}

		if outputFormat == "json" {
			enc := json.NewEncoder(os.Stdout)
			enc.SetIndent("", "  ")
			enc.Encode(result)
			return
		}

		fmt.Println(titleStyle.Render("🔍 Запрос: ") + queryStyle.Render(query))
		fmt.Println(mutedStyle.Render(fmt.Sprintf("⏱️  Время: %s", duration.Round(time.Millisecond))))
		fmt.Println()
		fmt.Println(formatSummary(result.Description))
		fmt.Println()
		fmt.Println(titleStyle.Render(fmt.Sprintf("📚 Исходные документы: %d", len(result.Results))))
		fmt.Println(formatResults(result.Results))
	},
}

var interactiveCmd = &cobra.Command{
	Use:     "interactive",
	Aliases: []string{"i", "repl"},
	Short:   "Запустить интерактивный режим",
	Run: func(cmd *cobra.Command, args []string) {
		client := NewClient(serverURL, timeout)

		// Проверяем подключение
		if err := client.Health(); err != nil {
			fmt.Println(errorStyle.Render("❌ Сервер недоступен: " + err.Error()))
			os.Exit(1)
		}

		p := tea.NewProgram(
			initialInteractiveModel(client),
			tea.WithAltScreen(),
			tea.WithMouseCellMotion(),
		)

		if _, err := p.Run(); err != nil {
			fmt.Println(errorStyle.Render("Ошибка: " + err.Error()))
			os.Exit(1)
		}
	},
}

func init() {
	rootCmd.PersistentFlags().StringVarP(&serverURL, "server", "s", "http://localhost:8080", "URL сервера")
	rootCmd.PersistentFlags().StringVarP(&outputFormat, "output", "o", "pretty", "Формат вывода: pretty, json")
	rootCmd.PersistentFlags().IntVarP(&timeout, "timeout", "t", 30, "Таймаут запроса в секундах")

	rootCmd.AddCommand(healthCmd)
	rootCmd.AddCommand(searchCmd)
	rootCmd.AddCommand(sumCmd)
	rootCmd.AddCommand(interactiveCmd)
}

func main() {
	if err := rootCmd.Execute(); err != nil {
		os.Exit(1)
	}
}
