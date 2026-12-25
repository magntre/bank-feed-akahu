package fakeprovider

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"net/http"
	"time"
)

const (
	Account        = "acc_invented_everyday"
	ForeignAccount = "acc_invented_travel"
)

type transaction struct {
	ID          string         `json:"_id,omitempty"`
	Date        string         `json:"date"`
	Description string         `json:"description"`
	Amount      jsontext.Value `json:"amount"`
}

type cursor struct {
	Next *string `json:"next"`
}

type balance struct {
	Currency string         `json:"currency"`
	Current  jsontext.Value `json:"current"`
}

type account struct {
	ID      string  `json:"_id"`
	Name    string  `json:"name"`
	Number  string  `json:"formatted_account"`
	Type    string  `json:"type"`
	Status  string  `json:"status"`
	Balance balance `json:"balance"`
}

type answer struct {
	Success bool    `json:"success"`
	Items   any     `json:"items"`
	Cursor  *cursor `json:"cursor,omitempty"`
}

func amount(text string) jsontext.Value { return jsontext.Value(text) }

func New(now func() time.Time, app, user string) http.Handler {
	daysAgo := func(days int) string { return now().AddDate(0, 0, -days).UTC().Format(time.RFC3339) }
	routes := http.NewServeMux()
	routes.HandleFunc("GET /v1/accounts", func(response http.ResponseWriter, _ *http.Request) {
		write(response, answer{Success: true, Items: []account{
			{Account, "Invented Everyday", "99-0000-0000000-00", "CHECKING", "ACTIVE", balance{"NZD", amount("1234.56")}},
			{ForeignAccount, "Invented Travel", "99-0000-0000000-01", "SAVINGS", "ACTIVE", balance{"AUD", amount("10")}},
		}})
	})
	routes.HandleFunc("GET /v1/accounts/"+Account+"/transactions", func(response http.ResponseWriter, request *http.Request) {
		query := request.URL.Query()
		if query.Get("start") == "" || query.Get("end") == "" {
			response.WriteHeader(http.StatusBadRequest)
			return
		}
		if query.Get("cursor") == "" {
			next := "second"
			write(response, answer{Success: true, Cursor: &cursor{&next}, Items: []transaction{
				{"trans_invented_3", daysAgo(1), "Invented cafe", amount("-4.50")},
				{"trans_invented_2", daysAgo(2), "Invented pay", amount("2500")},
			}})
			return
		}
		write(response, answer{Success: true, Cursor: &cursor{}, Items: []transaction{
			{"trans_invented_1", daysAgo(3), "Invented grocer", amount("-82.05")},
		}})
	})
	routes.HandleFunc("GET /v1/accounts/"+Account+"/transactions/pending", func(response http.ResponseWriter, _ *http.Request) {
		write(response, answer{Success: true, Items: []transaction{{"", daysAgo(0), "Invented fuel", amount("-60")}}})
	})
	return authorized(routes, app, user)
}

func authorized(next http.Handler, app, user string) http.Handler {
	return http.HandlerFunc(func(response http.ResponseWriter, request *http.Request) {
		if request.Header.Get("Authorization") != "Bearer "+user || request.Header.Get("X-Akahu-Id") != app {
			response.WriteHeader(http.StatusUnauthorized)
			return
		}
		next.ServeHTTP(response, request)
	})
}

func write(response http.ResponseWriter, body answer) {
	response.Header().Set("Content-Type", "application/json")
	_ = json.MarshalWrite(response, body)
}
