package main

import (
	"github.com/senthilkmm/chirpy/internal/auth"
	"encoding/json"
	"errors"
	"fmt"
	_ "github.com/lib/pq"
	"log"
	"net/http"
	"os"
	"database/sql"
	"strings"
	"sync/atomic"
	"github.com/senthilkmm/chirpy/internal/database"
	"github.com/joho/godotenv"
	"github.com/google/uuid"
	"sort"
	"time"
)

type User struct {
	ID		uuid.UUID	`json:"id"`
	CreatedAt	time.Time 	`json:"created_at"`
	UpdatedAt	time.Time	`json:"updated_at"`
	Email		string		`json:"email"`
	Token		string		`json:"token"`
	RefreshToken	string		`json:"refresh_token"`
	IsChirpyRed	bool		`json:"is_chirpy_red"`
}

type Chirp struct {
	ID		uuid.UUID	`json:"id"`
	CreatedAt	time.Time	`json:"created_at"`
	UpdatedAt	time.Time	`json:"updated_at"`
	Body		string		`json:"body"`
	UserID		uuid.UUID	`json:"user_id"`
}

func main() {
	godotenv.Load()

	dbURL := os.Getenv("DB_URL")
	secret := os.Getenv("SECRET")

	db, err := sql.Open("postgres", dbURL)
	if err != nil {
		log.Println("sql open:", err)
	}

	apiCfg := apiConfig{
		dbQueries: 	database.New(db),
		platform:	os.Getenv("PLATFORM"),
		jwtSecret:	secret,
		polkaKey:	os.Getenv("POLKA_KEY"),
	}

	mux := http.NewServeMux()
	mux.Handle("/app/", http.StripPrefix("/app", apiCfg.middlewareMetricsInc(http.FileServer(http.Dir(".")))))
	mux.Handle("/assets", http.FileServer(http.Dir("assets/")))

	mux.HandleFunc("GET /api/healthz", healthCheckHandler)
	// mux.HandleFunc("POST /api/validate_chirp", validateHandler)
	mux.HandleFunc("POST /api/login", apiCfg.loginHandler)
	mux.HandleFunc("POST /api/refresh", apiCfg.refreshHandler)
	mux.HandleFunc("POST /api/revoke", apiCfg.revokeHandler)
	mux.HandleFunc("POST /api/users", apiCfg.userHandler)
	mux.HandleFunc("PUT /api/users", apiCfg.userUpdateHandler)
	mux.HandleFunc("POST /api/polka/webhooks", apiCfg.polkaWebhookHanlder)
	mux.HandleFunc("POST /api/chirps", apiCfg.chirpHandler)
	mux.HandleFunc("GET /api/chirps", apiCfg.getChirpsHandler)
	mux.HandleFunc("GET /api/chirps/{chirpID}", apiCfg.getChirpByIDHandler)
	mux.HandleFunc("DELETE /api/chirps/{chirpID}", apiCfg.deleteChirpByIDHandler)
	mux.HandleFunc("GET /admin/metrics", apiCfg.metricsHandler)
	mux.HandleFunc("POST /admin/reset", apiCfg.resetHandler)
	srv := http.Server{Addr: ":8080", Handler: mux}
	log.Println("Starting server on :8080...")
	log.Fatal(srv.ListenAndServe())
}

func healthCheckHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	w.Write([]byte(http.StatusText(http.StatusOK)))
}

type apiConfig struct {
	fileserverHits 	atomic.Int32
	dbQueries 	*database.Queries
	platform	string	
	jwtSecret	string
	polkaKey	string
}

func (cfg *apiConfig) middlewareMetricsInc(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cfg.fileserverHits.Add(1)
		next.ServeHTTP(w, r)
	})
}

func (cfg *apiConfig) metricsHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	html := fmt.Sprintf("<html>\n\t<body>\n\t\t<h1>Welcome, Chirpy Admin</h1>\n\t\t<p>Chirpy has been visited %d times!</p>\n\t</body>\n</html>\n", cfg.fileserverHits.Load())
	fmt.Fprintf(w, html)
}

func (cfg *apiConfig) resetHandler(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	if cfg.platform != "dev" {
		respondWithError(w, 403, "Forbidden")
		return
	}

	cfg.fileserverHits.Store(0)
	cfg.dbQueries.DeleteAllUsers(ctx)
	w.WriteHeader(http.StatusOK)
}

/*
func validateHandler(w http.ResponseWriter, r *http.Request) {
	type parameters struct {
		Body string `json:"body"`
	}

	decoder := json.NewDecoder(r.Body)
	params := parameters{}
	err := decoder.Decode(&params)
	if err != nil {
		respondWithError(w, 400, "error while decoding")
		return
	}

	body := params.Body
	respondWithJson(w, 200, map[string]string{"cleaned_body": cleaned})

}
*/

func clean(body string) string {
	profane := map[string]bool{
		"kerfuffle": true,
		"sharbert":  true,
		"fornax":    true,
	}

	words := strings.Split(body, " ")
	for i, word := range words {
		if profane[strings.ToLower(word)] {
			words[i] = "****"
		}
	}
	return strings.Join(words, " ")
}

func (cfg *apiConfig) revokeHandler(w http.ResponseWriter, r *http.Request) {
	refreshTokenParam, err := auth.GetBearerToken(r.Header)
	if err != nil {
		respondWithError(w, http.StatusUnauthorized, "Invalid refresh token")
		return
	}

	err = cfg.dbQueries.RevokeRefreshToken(r.Context(), refreshTokenParam)
	if err != nil {
		respondWithError(w, http.StatusInternalServerError, "error revoking ref token")
		return
	}

	w.WriteHeader(http.StatusNoContent)
}

func (cfg *apiConfig) refreshHandler(w http.ResponseWriter, r *http.Request) {
	refreshTokenParam, err := auth.GetBearerToken(r.Header)
	if err != nil {
		respondWithError(w, http.StatusUnauthorized, "error getting bearer token")
		return                                                                                                                                                                                    
        } 

	dbRefToken, err := cfg.dbQueries.GetRefreshToken(r.Context(), refreshTokenParam)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			respondWithError(w, http.StatusUnauthorized, "Invalid refresh token")
			return
		}
		log.Println("Error getting refreshToken:", err)
		respondWithError(w, http.StatusInternalServerError, "error getting refreshToken")
		return
	}

	if time.Now().UTC().After(dbRefToken.ExpiresAt) || dbRefToken.RevokedAt.Valid {
		respondWithError(w, http.StatusUnauthorized, "Refresh token expired/revoked")
		return
	}

	jwtToken, err := auth.MakeJWT(dbRefToken.UserID, cfg.jwtSecret, time.Hour)
	if err != nil {
		respondWithError(w, http.StatusInternalServerError, "error generating access (JWT) token")
		return
	}

	respondWithJson(w, http.StatusOK, map[string]string{"token": jwtToken})
}

func (cfg *apiConfig) loginHandler(w http.ResponseWriter, r *http.Request) {
	type parameters struct {
		Email		string
		Password	string
	}

	ctx := r.Context()
	decoder := json.NewDecoder(r.Body)
	params := parameters{}
	err := decoder.Decode(&params)
	if err != nil {
		respondWithError(w, 400, "error while decoding")
		return
	}

	
	dbUser, err := cfg.dbQueries.GetUserByEmail(ctx, params.Email)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			respondWithError(w, http.StatusUnauthorized, "Incorrect email or password")
			return                                                                                                                                                                            
		}                                                                                                                                                                                         
		log.Println("Error getting user:", err)
		respondWithError(w, 500, "error getting user")
		return 
	}

	match, err := auth.CheckPasswordHash(params.Password, dbUser.HashedPassword)
	if err != nil || !match {
		respondWithError(w, http.StatusUnauthorized, "Incorrect email or password")
		return
	}

	jwtToken, err := auth.MakeJWT(dbUser.ID, cfg.jwtSecret, time.Hour)
	if err != nil {
		respondWithError(w, 400, "error getting jwt")
		return
	}

	refreshToken := auth.MakeRefreshToken()
	_, err = cfg.dbQueries.CreateRefreshToken(ctx, database.CreateRefreshTokenParams{
		Token:		refreshToken,
		UserID:		dbUser.ID,
		ExpiresAt:	time.Now().UTC().Add(60 * 24 * time.Hour),
	})

	if err != nil {
		respondWithError(w, http.StatusInternalServerError, "error storing refresh token in DB")
		return
	}

	user := User{
		ID: dbUser.ID,
		CreatedAt: dbUser.CreatedAt,
		UpdatedAt: dbUser.UpdatedAt,
		Email: dbUser.Email,
		Token: jwtToken,
		RefreshToken: refreshToken,
		IsChirpyRed: dbUser.IsChirpyRed,
	}

	respondWithJson(w, http.StatusOK, user)
}

func (cfg *apiConfig) userUpdateHandler(w http.ResponseWriter, r *http.Request) {
	accessToken, err := auth.GetBearerToken(r.Header)
	if err != nil {
		respondWithError(w, http.StatusUnauthorized, "invalid access token")
		return
	}

	userID, err := auth.ValidateJWT(accessToken, cfg.jwtSecret)
	if err != nil {
		respondWithError(w, http.StatusUnauthorized, "error validating JWT")
		return
	}

	type parameters struct {
		Email		string
		Password	string
	}

	decoder := json.NewDecoder(r.Body)
	params := parameters{}
	err = decoder.Decode(&params)
	if err != nil {
		respondWithError(w, http.StatusBadRequest, "error while decoding")
		return
	}

	hash, err := auth.HashPassword(params.Password)
	if err != nil {
		respondWithError(w, http.StatusBadRequest, "error hashing password")
		return
	}

	dbUser, err := cfg.dbQueries.UpdateUser(r.Context(), database.UpdateUserParams{
		Email: params.Email,
		HashedPassword: hash,
		ID: userID,
	})
	if err != nil {
		respondWithError(w, http.StatusInternalServerError, "error updating user")
		return
	}

	user := User{
		ID: dbUser.ID,
		CreatedAt: dbUser.CreatedAt,
		UpdatedAt: dbUser.UpdatedAt,
		Email: dbUser.Email,
		IsChirpyRed: dbUser.IsChirpyRed,
	}

	respondWithJson(w, http.StatusOK, user)
}

func (cfg *apiConfig) polkaWebhookHanlder(w http.ResponseWriter, r *http.Request) {
	apiKey, err := auth.GetAPIKey(r.Header)
	if err != nil || apiKey != cfg.polkaKey {
		respondWithError(w, http.StatusUnauthorized, "invalid api key")
		return
	}

	type parameters struct {
		Event	string
		Data	map[string]string
	}

	decoder := json.NewDecoder(r.Body)
	params := parameters{}
	err = decoder.Decode(&params)
	if err != nil {
		respondWithError(w, http.StatusBadRequest, "error while decoding")
		return
	}

	if params.Event != "user.upgraded" {
		w.WriteHeader(http.StatusNoContent)
		return
	}

	userID, err := uuid.Parse(params.Data["user_id"])

	_, err = cfg.dbQueries.UpgradeUserToChirpyRed(r.Context(), userID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			respondWithError(w, http.StatusNotFound, "user not found")
			return
		}
		respondWithError(w, http.StatusInternalServerError, "error upgrading user")
		return
	}
	
	w.WriteHeader(http.StatusNoContent)
}

func (cfg *apiConfig) userHandler(w http.ResponseWriter, r *http.Request) {
	type parameters struct {
		Email 		string 
		Password	string
	}
	
	ctx := r.Context()
	decoder := json.NewDecoder(r.Body)
	params := parameters{}
	err := decoder.Decode(&params)
	if err != nil {
		respondWithError(w, 400, "error while decoding")
		return
	}

	hash, err := auth.HashPassword(params.Password)
	if err != nil {
		respondWithError(w, 400, "error hashing password")
		return
	}

	dbUser, err := cfg.dbQueries.CreateUser(ctx, database.CreateUserParams{
		Email:	params.Email,
		HashedPassword:	hash,
	})
	if err != nil {
		respondWithError(w, 500, "error creating user")
		return
	}

	user := User{
		ID: dbUser.ID,
		CreatedAt: dbUser.CreatedAt,
		UpdatedAt: dbUser.UpdatedAt,
		Email: dbUser.Email,
		IsChirpyRed: dbUser.IsChirpyRed,
	}

	respondWithJson(w, 201, user)
}

func (cfg *apiConfig) chirpHandler(w http.ResponseWriter, r *http.Request) {
	type parameters struct {
		Body	string		`json:"body"`
	}

	ctx := r.Context()
	decoder := json.NewDecoder(r.Body)
	params := parameters{}
	err := decoder.Decode(&params)
	if err != nil {
		respondWithError(w, 400, "error while decoding")
		return
	}

	token, err := auth.GetBearerToken(r.Header)
	if err != nil {
		respondWithError(w, http.StatusUnauthorized, "error getting bearer token")
		return
	}
	userID, err := auth.ValidateJWT(token, cfg.jwtSecret)
	if err != nil {
		respondWithError(w, http.StatusUnauthorized, "error validating JWT")
		return
	}

	if len(params.Body) > 140 {
		respondWithError(w, 400, "Chirp is too long")
		return
	}

	cleaned := clean(params.Body)

	dbChirp, err := cfg.dbQueries.CreateChirp(ctx, database.CreateChirpParams{
		Body: cleaned,
		UserID: userID,
	})
	if err != nil {
		log.Println("Error saving chirp:", err)
		respondWithError(w, 500, "error saving chirp")
		return
	}

	chirp := Chirp{
		ID: 		dbChirp.ID,
		CreatedAt: 	dbChirp.CreatedAt,
		UpdatedAt: 	dbChirp.UpdatedAt,
		Body:		dbChirp.Body,
		UserID:		userID,
	}

	respondWithJson(w, 201, chirp)
}

func (cfg *apiConfig) getChirpsHandler(w http.ResponseWriter, r *http.Request) {
	var dbChirps []database.Chirp
	var err error

	authorIDStr := r.URL.Query().Get("author_id")
	if authorIDStr != "" {
		authorID, err := uuid.Parse(authorIDStr)
		if err != nil {
			respondWithError(w, http.StatusBadRequest, "invalid author_id")
			return
		}

		dbChirps, err = cfg.dbQueries.GetChirpsByUserID(r.Context(), authorID)
		if err != nil {
			respondWithError(w, http.StatusInternalServerError, "error getting chirps")
			return
		}
	} else {
		dbChirps, err = cfg.dbQueries.GetChirps(r.Context())
		if err != nil {
			log.Println("Error getting chirps:", err)
			respondWithError(w, 500, "error getting chirps")
			return
		}
	}

	chirps := []Chirp{}
	for _, dbChirp := range dbChirps {
		chirp := Chirp{
			ID:             dbChirp.ID,
			CreatedAt:      dbChirp.CreatedAt,
			UpdatedAt:      dbChirp.UpdatedAt,
			Body:           dbChirp.Body,
			UserID:         dbChirp.UserID,
		}
		chirps = append(chirps, chirp)
	}

	sortBy := r.URL.Query().Get("sort")
	if sortBy != "" {
		if sortBy == "desc" {
			sort.Slice(chirps, func(i, j int) bool { 
				return chirps[i].CreatedAt.After(chirps[j].CreatedAt)
			})
		}
	}

	respondWithJson(w, 200, chirps)
}

func (cfg *apiConfig) getChirpByIDHandler(w http.ResponseWriter, r *http.Request) {
	chirpIDStr := r.PathValue("chirpID")
	chirpID, err := uuid.Parse(chirpIDStr)
	if err != nil {
		respondWithError(w, 400, "error parsing chirpID")
		return
	}

	dbChirp, err := cfg.dbQueries.GetChirpByID(r.Context(), chirpID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			respondWithError(w, http.StatusNotFound, "chirp not found")
			return
		}
		log.Println("Error getting chrip:", err)
		respondWithError(w, 500, "error getting chirp")
		return
	}

	chirp := Chirp{
		ID:		dbChirp.ID,
		CreatedAt:	dbChirp.CreatedAt,
		UpdatedAt: 	dbChirp.UpdatedAt,
		Body:		dbChirp.Body,
		UserID:		dbChirp.UserID,
	}

	respondWithJson(w, http.StatusOK, chirp)
}

func (cfg *apiConfig) deleteChirpByIDHandler(w http.ResponseWriter, r *http.Request) {
	chirpIDStr := r.PathValue("chirpID")
	chirpID, err := uuid.Parse(chirpIDStr)
	if err != nil {
		respondWithError(w, http.StatusBadRequest, "error parsing chirpID")
		return
	}

	accessToken, err := auth.GetBearerToken(r.Header)
	if err != nil {
		respondWithError(w, http.StatusUnauthorized, "error getting access token")
		return
	}

	userID, err := auth.ValidateJWT(accessToken, cfg.jwtSecret)
	if err != nil {
		respondWithError(w, http.StatusUnauthorized, "invalid access token")
		return
	}

	ctx := r.Context()
	dbChirp, err := cfg.dbQueries.GetChirpByID(ctx, chirpID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			respondWithError(w, http.StatusNotFound, "chirp not found")
			return
		}
		respondWithError(w, http.StatusInternalServerError, "error getting chirp")
		return
	}

	if dbChirp.UserID != userID {
		respondWithError(w, http.StatusForbidden, "delete chirp not allowed")
		return
	}

	err = cfg.dbQueries.DeleteChirpByID(r.Context(), database.DeleteChirpByIDParams{
		ID:	chirpID,
		UserID:	userID,
	})
	if err != nil {
		respondWithError(w, http.StatusInternalServerError, "error deleting chirp")
		return
	}

	w.WriteHeader(http.StatusNoContent)
}

func respondWithError(w http.ResponseWriter, code int, msg string) error {
	return respondWithJson(w, code, map[string]string{"error": msg})
}

func respondWithJson(w http.ResponseWriter, code int, payload interface{}) error {
	response, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	w.Write(response)
	return nil
}
