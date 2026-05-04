package handlers

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"log"
	"net/http"
	"strconv"
	"strings"

	"forum/backend/internal/dto"
	"forum/backend/internal/services"
)

// APIFunc is a handler signature that returns an error instead of writing it directly.
type APIFunc func(w http.ResponseWriter, r *http.Request) error

// ErrorHandlerAdapter converts an APIFunc into a standard http.HandlerFunc.
// It executes the handler and, on error, logs the internal detail and writes a
// client-safe error response derived from getAPIError.
func ErrorHandlerAdapter(h APIFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if err := h(w, r); err != nil {
			status, msg := getAPIError(err)
			log.Printf("[ERROR] %v", err)
			if IsAPIRequest(r) {
				writeJSON(w, status, dto.Response{Status: "error", Message: msg})
				return
			}

			handleHTMLError(w, status)
		}
	}
}

func IsAPIRequest(r *http.Request) bool {
	if strings.HasPrefix(r.URL.Path, "/api") {
		return true
	}

	accept := r.Header.Get("Accept")
	return strings.Contains(accept, "application/json")
}

func handleHTMLError(w http.ResponseWriter, status int) {
	switch status {
	case http.StatusBadRequest:
		ServeErrorPage(w, status, "400")
	case http.StatusUnauthorized:
		ServeErrorPage(w, status, "401")
	case http.StatusForbidden:
		ServeErrorPage(w, status, "403")
	case http.StatusNotFound:
		ServeErrorPage(w, status, "404")
	case http.StatusMethodNotAllowed:
		ServeErrorPage(w, status, "405")
	default:
		ServeErrorPage(w, http.StatusInternalServerError, "500")
	}
}
// getAPIError maps an error to a safe HTTP status code and a client-safe message.
// Internal/unknown errors are masked to prevent leaking implementation details.
func getAPIError(err error) (int, string) {
	var validationErr *services.ValidationError
	var conflictErr *services.ConflictError
	var notFoundErr *services.NotFoundError
	var internalErr *services.InternalError

	switch {
	case errors.As(err, &validationErr):
		return http.StatusBadRequest, validationErr.Msg
	case errors.As(err, &conflictErr):
		return http.StatusConflict, conflictErr.Msg
	case errors.As(err, &notFoundErr):
		return http.StatusNotFound, notFoundErr.Msg
	case errors.As(err, &internalErr):
		return http.StatusInternalServerError, "An unexpected error occurred"
	default:
		return http.StatusInternalServerError, "An unexpected error occurred"
	}
}

// isAPIRequest checks if the request is for an API endpoint.
func isAPIRequest(r *http.Request) bool {
	return len(r.URL.Path) >= 5 && r.URL.Path[:5] == "/api/"
}

// renderErrorPage renders the appropriate error page template based on the status code.
func renderErrorPage(w http.ResponseWriter, status int, msg string) {
	templateName := "" // default
	switch status {
	case http.StatusNotFound:
		templateName = "404.html"
	case http.StatusForbidden:
		templateName = "403.html"
	case http.StatusInternalServerError:
		templateName = "500.html"
	default:
		templateName = "500.html"
	}

	tmpl, err := template.ParseFiles("templates/" + templateName)
	if err != nil {
		log.Printf("[ERROR] Failed to parse error template %s: %v", templateName, err)
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "text/html")
	w.WriteHeader(status)
	data := struct {
		Message string
		Status  int
	}{
		Message: msg,
		Status:  status,
	}
	if err := tmpl.Execute(w, data); err != nil {
		log.Printf("[ERROR] Failed to execute error template: %v", err)
	}
}

// writeError writes a JSON error response using a standardized status DTO.
func writeError(w http.ResponseWriter, message string, status int) {
	writeJSON(w, status, dto.Response{Status: "error", Message: message})
}

// writeSuccess writes a standardized success response with optional data.
func writeSuccess(w http.ResponseWriter, status int, message string, data any) {
	writeJSON(w, status, dto.Response{Status: "success", Message: message, Data: data})
}

// writeJSON writes the payload as JSON with the given HTTP status code.
func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(payload); err != nil {
		log.Printf("[ERROR] Failed to write JSON response: %v", err)
	}
}

// statusCodeFromServiceError returns the appropriate HTTP status for a service error.
func statusCodeFromServiceError(err error) int {
	status, _ := getAPIError(err)
	return status
}

// getURLParamInt safely retrieves an integer URL parameter and returns a validation error if missing or invalid.
func getURLParamInt(r *http.Request, param string) (int, error) {
	valStr := r.PathValue(param)
	if valStr == "" {
		return 0, services.NewValidationError(fmt.Sprintf("%s is required", param))
	}

	val, err := strconv.Atoi(valStr)
	if err != nil || val <= 0 {
		return 0, services.NewValidationError(fmt.Sprintf("invalid %s", param))
	}

	return val, nil
}

// safeTemplateExecute executes a template with buffering to prevent partial writes on error.
// This prevents the "superfluous response.WriteHeader call" error when template execution fails.
func safeTemplateExecute(w http.ResponseWriter, t *template.Template, name string, data any) error {
	var buf bytes.Buffer
	if err := t.ExecuteTemplate(&buf, name, data); err != nil {
		return err
	}
	// If template executed successfully, write to response
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, err := buf.WriteTo(w)
	return err
}

// ServeErrorPage renders an error page (404, 500, etc.) from templates.
func ServeErrorPage(w http.ResponseWriter, status int, templateName string) {
	tmpl, err := template.ParseFiles("templates/" + templateName + ".html")
	if err != nil {
		log.Printf("[ERROR] Failed to parse error template: %v", err)
		w.WriteHeader(status)
		w.Header().Set("Content-Type", "text/plain")
		fmt.Fprintf(w, "Error %d", status)
		return
	}
	
	w.WriteHeader(status)
	if err := safeTemplateExecute(w, tmpl, templateName, nil); err != nil {
		log.Printf("[ERROR] Failed to render error template: %v", err)
	}
}
