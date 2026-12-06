package main

import (
	"database/sql"
	"fmt"
	"html/template"
	"log"
	"net/http"
	"strconv"
	"strings"
	"unicode/utf8"
)

type IdomaTranslationSuggestion struct {
	ID           int64
	UserID       int
	Username     string
	English      string
	Idoma        string
	Dialect      string
	Source       string
	Notes        string
	CreatedAt    string
}

type AdminIdomaSuggestionsPage struct {
	Title       string
	Suggestions []IdomaTranslationSuggestion
	Message     string
}

var idomaSuggestionDialects = map[string]bool{
	"Unspecified": true,
	"Otukpo":      true,
	"Edumoga":     true,
	"Oglewu":      true,
	"Agatu":       true,
	"Ado":         true,
	"Okpoga":      true,
	"Otukpa":      true,
	"Orokam":      true,
	"Owukpa":      true,
	"Other":       true,
}

func validIdomaSuggestionDialect(dialect string) bool {
	return idomaSuggestionDialects[strings.TrimSpace(dialect)]
}

func idomaSuggestionSubmitHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed.", http.StatusMethodNotAllowed)
		return
	}
	if !validSameOriginRequest(r) {
		http.Error(w, "Invalid request origin.", http.StatusForbidden)
		return
	}
	userID, loggedIn := getUserIDFromSession(r)
	if !loggedIn {
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, 8<<10)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "Suggestion is too large or invalid.", http.StatusRequestEntityTooLarge)
		return
	}

	english := strings.TrimSpace(r.FormValue("english"))
	idoma := strings.TrimSpace(r.FormValue("idoma"))
	dialect := strings.TrimSpace(r.FormValue("dialect"))
	source := strings.TrimSpace(r.FormValue("source"))
	notes := strings.TrimSpace(r.FormValue("notes"))
	if english == "" || idoma == "" || source == "" || !validIdomaSuggestionDialect(dialect) {
		http.Error(w, "English, Idoma, a valid dialect, and a source are required.", http.StatusBadRequest)
		return
	}
	if utf8.RuneCountInString(english) > 1000 || utf8.RuneCountInString(idoma) > 2000 ||
		utf8.RuneCountInString(source) > 300 || utf8.RuneCountInString(notes) > 1000 {
		http.Error(w, "One or more fields exceed the allowed length.", http.StatusBadRequest)
		return
	}

	_, err := db.Exec(`
		INSERT INTO idoma_translation_suggestions
			(user_id, english, idoma, dialect, source, notes)
		VALUES ($1, $2, $3, $4, $5, $6)
	`, userID, english, idoma, dialect, source, notes)
	if err != nil {
		log.Println("Unable to save Idoma translation suggestion:", err)
		http.Error(w, "Unable to save your suggestion right now.", http.StatusInternalServerError)
		return
	}

	http.Redirect(w, r, "/ai/translate?submitted=1", http.StatusSeeOther)
}

func adminIdomaSuggestionsHandler(w http.ResponseWriter, r *http.Request) {
	userID, loggedIn := getUserIDFromSession(r)
	if !loggedIn {
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	}
	role := getAdminRole(userID)
	if role != "owner" && role != "admin" {
		http.Error(w, "You are not authorized to review Idoma translations.", http.StatusForbidden)
		return
	}

	if r.Method == http.MethodPost {
		if !validSameOriginRequest(r) {
			http.Error(w, "Invalid request origin.", http.StatusForbidden)
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, 8<<10)
		if err := r.ParseForm(); err != nil {
			http.Error(w, "Review request is too large or invalid.", http.StatusRequestEntityTooLarge)
			return
		}
		id, err := strconv.ParseInt(r.FormValue("suggestion_id"), 10, 64)
		if err != nil || id <= 0 {
			http.Error(w, "Invalid suggestion ID.", http.StatusBadRequest)
			return
		}
		decision := strings.TrimSpace(r.FormValue("decision"))
		if decision != "approved" && decision != "rejected" {
			http.Error(w, "Choose approve or reject.", http.StatusBadRequest)
			return
		}
		reviewNote := strings.TrimSpace(r.FormValue("review_note"))
		if utf8.RuneCountInString(reviewNote) > 1500 {
			http.Error(w, "Review notes must be 1,500 characters or fewer.", http.StatusBadRequest)
			return
		}

		speakerConfirmed := r.FormValue("speaker_confirmed") == "yes"
		speakerDialect := strings.TrimSpace(r.FormValue("speaker_dialect"))
		if decision == "approved" && (!speakerConfirmed || !validIdomaSuggestionDialect(speakerDialect) || speakerDialect == "Unspecified") {
			http.Error(w, "Approval requires confirmation from a fluent speaker and their dialect.", http.StatusBadRequest)
			return
		}

		tx, err := db.BeginTx(r.Context(), nil)
		if err != nil {
			http.Error(w, "Unable to start the translation review.", http.StatusInternalServerError)
			return
		}
		defer tx.Rollback()

		var suggestion IdomaTranslationSuggestion
		err = tx.QueryRow(`
			SELECT user_id, english, idoma, dialect, source, notes
			FROM idoma_translation_suggestions
			WHERE id = $1 AND status = 'pending'
			FOR UPDATE
		`, id).Scan(
			&suggestion.UserID,
			&suggestion.English,
			&suggestion.Idoma,
			&suggestion.Dialect,
			&suggestion.Source,
			&suggestion.Notes,
		)
		if err == sql.ErrNoRows {
			http.Error(w, "Pending suggestion not found.", http.StatusNotFound)
			return
		}
		if err != nil {
			log.Println("Unable to load Idoma suggestion for review:", err)
			http.Error(w, "Unable to load the suggestion.", http.StatusInternalServerError)
			return
		}
		if suggestion.UserID == userID {
			http.Error(w, "You cannot review your own translation suggestion.", http.StatusForbidden)
			return
		}

		if decision == "approved" {
			dictionaryNotes := fmt.Sprintf(
				"Community suggestion #%d; fluent-speaker review recorded for %s dialect. Submitter notes: %s",
				id, speakerDialect, suggestion.Notes,
			)
			_, err = tx.Exec(`
				INSERT INTO idoma_language_data
					(english, idoma, type, status, source, notes, dialect)
				VALUES ($1, $2, 'phrase', 'verified', $3, $4, $5)
			`, suggestion.English, suggestion.Idoma, suggestion.Source, dictionaryNotes, suggestion.Dialect)
			if err != nil {
				log.Println("Unable to add reviewed Idoma translation:", err)
				http.Error(w, "Unable to add the reviewed translation.", http.StatusInternalServerError)
				return
			}
		}

		_, err = tx.Exec(`
			UPDATE idoma_translation_suggestions
			SET status = $1, reviewed_by = $2, speaker_confirmed = $3,
			    speaker_dialect = $4, review_note = $5, reviewed_at = CURRENT_TIMESTAMP
			WHERE id = $6 AND status = 'pending'
		`, decision, userID, decision == "approved" && speakerConfirmed, speakerDialect, reviewNote, id)
		if err != nil {
			log.Println("Unable to save Idoma suggestion review:", err)
			http.Error(w, "Unable to save the review.", http.StatusInternalServerError)
			return
		}

		_, err = tx.Exec(`
			INSERT INTO admin_audit_log (actor_id, target_user_id, action, details)
			VALUES ($1, $2, $3, $4)
		`, userID, suggestion.UserID, "idoma_suggestion_"+decision, fmt.Sprintf("Suggestion %d: %s", id, reviewNote))
		if err != nil {
			log.Println("Unable to record Idoma suggestion review:", err)
			http.Error(w, "Unable to record the review.", http.StatusInternalServerError)
			return
		}
		if err := tx.Commit(); err != nil {
			log.Println("Unable to commit Idoma translation review:", err)
			http.Error(w, "Unable to complete the review.", http.StatusInternalServerError)
			return
		}

		http.Redirect(w, r, "/admin/idoma-suggestions?reviewed=1", http.StatusSeeOther)
		return
	}
	if r.Method != http.MethodGet {
		http.Error(w, "Method not allowed.", http.StatusMethodNotAllowed)
		return
	}

	rows, err := db.Query(`
		SELECT s.id, s.user_id, u.username, s.english, s.idoma, s.dialect,
		       s.source, s.notes, TO_CHAR(s.created_at, 'YYYY-MM-DD HH24:MI')
		FROM idoma_translation_suggestions s
	JOIN users u ON u.id = s.user_id
		WHERE s.status = 'pending'
		ORDER BY s.created_at ASC
		LIMIT 200
	`)
	if err != nil {
		log.Println("Unable to load pending Idoma suggestions:", err)
		http.Error(w, "Unable to load Idoma suggestions.", http.StatusInternalServerError)
		return
	}
	defer rows.Close()

	var suggestions []IdomaTranslationSuggestion
	for rows.Next() {
		var suggestion IdomaTranslationSuggestion
		if err := rows.Scan(
			&suggestion.ID, &suggestion.UserID, &suggestion.Username,
			&suggestion.English, &suggestion.Idoma, &suggestion.Dialect,
			&suggestion.Source, &suggestion.Notes, &suggestion.CreatedAt,
		); err != nil {
			http.Error(w, "Unable to read Idoma suggestions.", http.StatusInternalServerError)
			return
		}
		suggestions = append(suggestions, suggestion)
	}
	if err := rows.Err(); err != nil {
		http.Error(w, "Unable to finish reading Idoma suggestions.", http.StatusInternalServerError)
		return
	}

	message := ""
	if r.URL.Query().Get("reviewed") == "1" {
		message = "The suggestion review was saved."
	}
	tmpl, err := template.ParseFiles("templates/admin_idoma_suggestions.html")
	if err != nil {
		log.Println("Unable to load Idoma suggestion review page:", err)
		http.Error(w, "Unable to load Idoma suggestion review page.", http.StatusInternalServerError)
		return
	}
	data := AdminIdomaSuggestionsPage{
		Title:       "Review Idoma Suggestions - IDOMA HUB",
		Suggestions: suggestions,
		Message:     message,
	}
	if err := tmpl.Execute(w, data); err != nil {
		log.Println("Unable to display Idoma suggestions:", err)
	}
}
