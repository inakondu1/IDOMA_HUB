package main

import (
	"database/sql"
	"fmt"
	"html/template"
	"log"
	"net/http"
	"os"
	"time"

	"github.com/cloudinary/cloudinary-go/v2"
	"golang.org/x/crypto/bcrypt"
)

var db *sql.DB
var cld *cloudinary.Cloudinary

type PageData struct {
	Title      string
	Registered bool
	Error      string
	Success    string
	Token      string
}

func homeHandler(w http.ResponseWriter, r *http.Request) {
	tmpl, err := template.ParseFiles("templates/home.html")
	if err != nil {
		http.Error(w, "Unable to load page", http.StatusInternalServerError)
		log.Println(err)
		return
	}

	data := PageData{
		Title: "IDOMA HUB",
	}

	err = tmpl.Execute(w, data)
	if err != nil {
		http.Error(w, "Unable to display page", http.StatusInternalServerError)
		log.Println(err)
	}
}

func registerPageHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodPost {
		username := r.FormValue("username")
		email := r.FormValue("email")
		password := r.FormValue("password")
		confirmPassword := r.FormValue("confirm_password")

		if password != confirmPassword {
			http.Redirect(w, r, "/register?error=password_mismatch", http.StatusSeeOther)
			return
		}

		if len(password) < 8 {
			http.Redirect(w, r, "/register?error=password_short", http.StatusSeeOther)
			return
		}

		hashedPassword, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
		if err != nil {
			http.Error(w, "Unable to secure password.", http.StatusInternalServerError)
			log.Println(err)
			return
		}

		_, err = db.Exec(
			"INSERT INTO users (username, email, password) VALUES ($1, $2, $3)",
			username,
			email,
			string(hashedPassword),
		)
		if err != nil {
			http.Redirect(w, r, "/register?error=account_exists", http.StatusSeeOther)
			log.Println(err)
			return
		}

		http.Redirect(w, r, "/login?registered=1", http.StatusSeeOther)
		return
	}

	tmpl, err := template.ParseFiles("templates/register.html")
	if err != nil {
		http.Error(w, "Unable to load registration page", http.StatusInternalServerError)
		log.Println(err)
		return
	}

	data := PageData{
		Registered: r.URL.Query().Get("registered") == "1",
		Error:      map[string]string{"password_mismatch": "Your passwords do not match. Please check both fields and try again.", "password_short": "Your password must contain at least 8 characters.", "account_exists": "This username or email may already be registered. Please log in or check your details."}[r.URL.Query().Get("error")],
		Title:      "Create Account - IDOMA HUB",
	}

	err = tmpl.Execute(w, data)
	if err != nil {
		http.Error(w, "Unable to display registration page", http.StatusInternalServerError)
		log.Println(err)
	}
}

func loginPageHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodPost {
		usernameOrEmail := r.FormValue("username")
		password := r.FormValue("password")

		var userID int
		var storedPassword string

		err := db.QueryRow(
			"SELECT id, password FROM users WHERE username = $1 OR email = $2",
			usernameOrEmail,
			usernameOrEmail,
		).Scan(&userID, &storedPassword)

		if err != nil {
			http.Redirect(w, r, "/login?error=login_invalid", http.StatusSeeOther)
			return
		}

		err = bcrypt.CompareHashAndPassword([]byte(storedPassword), []byte(password))
		if err != nil {
			http.Redirect(w, r, "/login?error=login_invalid", http.StatusSeeOther)
			return
		}

		sessionID, err := createSession(userID)
		if err != nil {
			http.Error(w, "Unable to create login session.", http.StatusInternalServerError)
			log.Println(err)
			return
		}

		setSessionCookie(w, sessionID)
		http.Redirect(w, r, "/dashboard", http.StatusSeeOther)
		return
	}

	if r.Method != http.MethodGet {
		http.Error(w, "Method not allowed.", http.StatusMethodNotAllowed)
		return
	}

	tmpl, err := template.ParseFiles("templates/login.html")
	if err != nil {
		http.Error(w, "Unable to load login page", http.StatusInternalServerError)
		log.Println(err)
		return
	}

	data := PageData{
		Registered: r.URL.Query().Get("registered") == "1",
		Error:      map[string]string{"login_invalid": "We couldn't sign you in. Check your username or email and password, then try again."}[r.URL.Query().Get("error")],
		Title:      "Login - IDOMA HUB",
	}

	err = tmpl.Execute(w, data)
	if err != nil {
		http.Error(w, "Unable to display login page", http.StatusInternalServerError)
		log.Println(err)
	}
}

func main() {
	db = initDatabase()

	go func() {
		cleanupRecoveryRateLimits()

		ticker := time.NewTicker(6 * time.Hour)
		defer ticker.Stop()

		for range ticker.C {
			cleanupRecoveryRateLimits()
		}
	}()
	cld = initCloudinary()
	http.Handle("/static/uploads/posts/", http.StripPrefix("/static/uploads/posts/", http.FileServer(http.Dir(postUploadDir()))))
	http.Handle("/static/", http.StripPrefix("/static/", http.FileServer(http.Dir("static"))))

	http.HandleFunc("/static/manifest.webmanifest", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
			return
		}
		w.Header().Set("Content-Type", "application/manifest+json")
		http.ServeFile(w, r, "static/manifest.webmanifest")
	})

	http.HandleFunc("/sw.js", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
			return
		}
		w.Header().Set("Content-Type", "application/javascript; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		http.ServeFile(w, r, "static/sw.js")
	})

	http.HandleFunc("/", homeHandler)
	http.HandleFunc("/register", registerPageHandler)
	http.HandleFunc("/login", loginPageHandler)
	http.HandleFunc("/forgot-password", forgotPasswordHandler)
	http.HandleFunc("/forgot-username", forgotUsernameHandler)
	http.HandleFunc("/reset-password", resetPasswordHandler)
	http.HandleFunc("/dashboard", dashboardHandler)
	http.HandleFunc("/feed/new-count", newFeedPostCountHandler)
	http.HandleFunc("/creator-studio", creatorStudioHandler)
	http.HandleFunc("/admin/monetization", adminMonetizationHandler)
	http.HandleFunc("/status", createStatusHandler)
	http.HandleFunc("/status/reshare", statusReshareHandler)
	http.HandleFunc("/profile", profileHandler)
	http.HandleFunc("/profile-view", profileViewHandler)
	http.HandleFunc("/profile-picture", profilePictureUploadHandler)
	http.HandleFunc("/friends", friendsHandler)
	http.HandleFunc("/groups", groupsHandler)
	http.HandleFunc("/sports", sportsHandler)
	http.HandleFunc("/anonymous", anonymousHandler)
	http.HandleFunc("/anonymous/online", anonymousOnlineHandler)
	http.HandleFunc("/groups/create", createGroupHandler)
	http.HandleFunc("/groups/view", groupViewHandler)
	http.HandleFunc("/groups/post", groupPostHandler)
	http.HandleFunc("/learning", learningHandler)
	http.HandleFunc("/homographs", idomaReferenceHandler)
	http.HandleFunc("/dialects", idomaReferenceHandler)
	http.HandleFunc("/speech-work", idomaReferenceHandler)
	http.HandleFunc("/build-sentences", idomaReferenceHandler)
	http.HandleFunc("/ai", aiHandler)
	http.HandleFunc("/ai/translate", aiTranslateHandler)
	http.HandleFunc("/ai/translate/suggest", idomaSuggestionSubmitHandler)
	http.HandleFunc("/admin/idoma-suggestions", adminIdomaSuggestionsHandler)
	http.HandleFunc("/bible", bibleHandler)
	http.HandleFunc("/culture", cultureHandler)
	http.HandleFunc("/lessons", lessonsHandler)
	http.HandleFunc("/words", wordsHandler)
	http.HandleFunc("/phrases", phrasesHandler)
	http.HandleFunc("/practice", practiceHandler)
	http.HandleFunc("/names", namesHandler)
	http.HandleFunc("/history", historyHandler)
	http.HandleFunc("/farm-produce", farmProduceHandler)
	http.HandleFunc("/notifications", notificationsHandler)
	http.HandleFunc("/messages/unread-count", unreadMessageCountHandler)
	http.HandleFunc("/messages", messagesHandler)

	http.HandleFunc("/calls/start", callStartHandler)
	http.HandleFunc("/calls/incoming", callIncomingHandler)
	http.HandleFunc("/calls/incoming-any", callIncomingAnyHandler)
	http.HandleFunc("/calls/action", callActionHandler)
	http.HandleFunc("/calls/signal", callSignalHandler)
	http.HandleFunc("/calls/events", callEventsHandler)
	http.HandleFunc("/story-reply", storyReplyHandler)
	http.HandleFunc("/post", createPostHandler)
	http.HandleFunc("/video-watch", videoWatchHandler)
	http.HandleFunc("/video-watch/start", videoWatchStartHandler)
	http.HandleFunc("/video-watch/complete", videoWatchCompleteHandler)
	http.HandleFunc("/like", likePostHandler)
	http.HandleFunc("/share", sharePostHandler)
	http.HandleFunc("/comment", createCommentHandler)
	http.HandleFunc("/delete-post", deletePostHandler)
	http.HandleFunc("/logout", logoutHandler)

	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}

	fmt.Println("IDOMA HUB is running on port " + port)
	log.Fatal(http.ListenAndServe(":"+port, nil))
}
