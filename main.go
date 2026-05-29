package main

import (
	"database/sql"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"

	_ "github.com/mattn/go-sqlite3"
)

type Plant struct {
	ID                int    `json:"id"`
	Name              string `json:"name"`
	Variety           string `json:"variety"`
	Location          string `json:"location"`
	WaterFrequency    int    `json:"water_frequency"`
	FertilizeFrequency int   `json:"fertilize_frequency"`
	CreatedAt         string `json:"created_at"`
	NeedsWatering     bool   `json:"needs_watering"`
}

type CareRecord struct {
	ID         int    `json:"id"`
	PlantID    int    `json:"plant_id"`
	PlantName  string `json:"plant_name"`
	Operator   string `json:"operator"`
	Action     string `json:"action"`
	ActionTime string `json:"action_time"`
}

type WaterReminder struct {
	PlantID          int    `json:"plant_id"`
	PlantName        string `json:"plant_name"`
	Location         string `json:"location"`
	LastWaterTime    string `json:"last_water_time"`
	WaterFrequency   int    `json:"water_frequency"`
	DaysSinceWatered int    `json:"days_since_watered"`
	NeedWater        bool   `json:"need_water"`
}

type RankItem struct {
	Operator string `json:"operator"`
	Count    int    `json:"count"`
}

var db *sql.DB

var validActions = map[string]bool{"浇水": true, "施肥": true, "修剪": true, "换盆": true}

func checkNeedsWatering(plantID int, waterFrequency int) bool {
	var lastWaterTime sql.NullString
	err := db.QueryRow(`
		SELECT MAX(action_time) FROM care_records
		WHERE plant_id = ? AND action = '浇水'
	`, plantID).Scan(&lastWaterTime)
	if err != nil {
		return true
	}

	if !lastWaterTime.Valid {
		return true
	}

	now := time.Now()
	t, err := time.ParseInLocation("2006-01-02 15:04:05", lastWaterTime.String, time.Local)
	if err != nil {
		t, _ = time.Parse("2006-01-02T15:04:05Z", lastWaterTime.String)
	}
	daysSinceWatered := int(now.Sub(t).Hours() / 24)

	return daysSinceWatered >= waterFrequency
}

func main() {
	port := flag.Int("port", 5900, "server port")
	flag.Parse()

	var err error
	db, err = sql.Open("sqlite3", "./plants.db")
	if err != nil {
		log.Fatal(err)
	}
	defer db.Close()

	if err = db.Ping(); err != nil {
		log.Fatal(err)
	}

	initDB()

	fs := http.FileServer(http.Dir("."))
	http.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/" {
			http.ServeFile(w, r, "./index.html")
			return
		}
		fs.ServeHTTP(w, r)
	})

	http.HandleFunc("/api/plants", handlePlants)
	http.HandleFunc("/api/plants/", handlePlantByID)
	http.HandleFunc("/api/records", handleRecords)
	http.HandleFunc("/api/records/", handleRecordsByPlant)
	http.HandleFunc("/api/reminders", handleReminders)
	http.HandleFunc("/api/rank", handleRank)

	log.Printf("Server starting on port %d...\n", *port)
	log.Fatal(http.ListenAndServe(fmt.Sprintf(":%d", *port), nil))
}

func initDB() {
	_, err := db.Exec(`
		CREATE TABLE IF NOT EXISTS plants (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			name TEXT NOT NULL,
			variety TEXT,
			location TEXT,
			water_frequency INTEGER NOT NULL,
			fertilize_frequency INTEGER NOT NULL,
			created_at DATETIME DEFAULT CURRENT_TIMESTAMP
		)
	`)
	if err != nil {
		log.Fatal(err)
	}

	_, err = db.Exec(`
		CREATE TABLE IF NOT EXISTS care_records (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			plant_id INTEGER NOT NULL,
			operator TEXT NOT NULL,
			action TEXT NOT NULL,
			action_time DATETIME DEFAULT CURRENT_TIMESTAMP,
			FOREIGN KEY(plant_id) REFERENCES plants(id)
		)
	`)
	if err != nil {
		log.Fatal(err)
	}
}

func handlePlants(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, DELETE, OPTIONS")
	w.Header().Set("Access-Control-Allow-Headers", "Content-Type")

	if r.Method == "OPTIONS" {
		w.WriteHeader(http.StatusOK)
		return
	}

	switch r.Method {
	case "GET":
		getPlants(w, r)
	case "POST":
		createPlant(w, r)
	default:
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
	}
}

func handlePlantByID(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, DELETE, OPTIONS")
	w.Header().Set("Access-Control-Allow-Headers", "Content-Type")

	if r.Method == "OPTIONS" {
		w.WriteHeader(http.StatusOK)
		return
	}

	idStr := strings.TrimPrefix(r.URL.Path, "/api/plants/")
	id, err := strconv.Atoi(idStr)
	if err != nil {
		http.Error(w, "Invalid plant ID", http.StatusBadRequest)
		return
	}

	switch r.Method {
	case "GET":
		getPlantByID(w, r, id)
	case "PUT":
		updatePlant(w, r, id)
	case "DELETE":
		deletePlant(w, r, id)
	default:
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
	}
}

func getPlants(w http.ResponseWriter, r *http.Request) {
	rows, err := db.Query("SELECT id, name, variety, location, water_frequency, fertilize_frequency, created_at FROM plants ORDER BY id DESC")
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	defer rows.Close()

	var plants []Plant
	for rows.Next() {
		var p Plant
		err := rows.Scan(&p.ID, &p.Name, &p.Variety, &p.Location, &p.WaterFrequency, &p.FertilizeFrequency, &p.CreatedAt)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		p.NeedsWatering = checkNeedsWatering(p.ID, p.WaterFrequency)
		plants = append(plants, p)
	}

	json.NewEncoder(w).Encode(plants)
}

func createPlant(w http.ResponseWriter, r *http.Request) {
	var p Plant
	if err := json.NewDecoder(r.Body).Decode(&p); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	if p.Name == "" || p.WaterFrequency <= 0 || p.FertilizeFrequency <= 0 {
		http.Error(w, "Invalid input", http.StatusBadRequest)
		return
	}

	result, err := db.Exec(`
		INSERT INTO plants (name, variety, location, water_frequency, fertilize_frequency)
		VALUES (?, ?, ?, ?, ?)
	`, p.Name, p.Variety, p.Location, p.WaterFrequency, p.FertilizeFrequency)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	id, _ := result.LastInsertId()
	p.ID = int(id)
	p.CreatedAt = time.Now().Format("2006-01-02 15:04:05")

	w.WriteHeader(http.StatusCreated)
	json.NewEncoder(w).Encode(p)
}

func getPlantByID(w http.ResponseWriter, r *http.Request, id int) {
	var p Plant
	err := db.QueryRow("SELECT id, name, variety, location, water_frequency, fertilize_frequency, created_at FROM plants WHERE id = ?", id).
		Scan(&p.ID, &p.Name, &p.Variety, &p.Location, &p.WaterFrequency, &p.FertilizeFrequency, &p.CreatedAt)
	if err == sql.ErrNoRows {
		http.Error(w, "Plant not found", http.StatusNotFound)
		return
	}
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	p.NeedsWatering = checkNeedsWatering(p.ID, p.WaterFrequency)
	json.NewEncoder(w).Encode(p)
}

func updatePlant(w http.ResponseWriter, r *http.Request, id int) {
	var p Plant
	if err := json.NewDecoder(r.Body).Decode(&p); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	_, err := db.Exec(`
		UPDATE plants SET name = ?, variety = ?, location = ?, water_frequency = ?, fertilize_frequency = ?
		WHERE id = ?
	`, p.Name, p.Variety, p.Location, p.WaterFrequency, p.FertilizeFrequency, id)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	p.ID = id
	json.NewEncoder(w).Encode(p)
}

func deletePlant(w http.ResponseWriter, r *http.Request, id int) {
	_, err := db.Exec("DELETE FROM care_records WHERE plant_id = ?", id)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	result, err := db.Exec("DELETE FROM plants WHERE id = ?", id)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	rowsAffected, _ := result.RowsAffected()
	if rowsAffected == 0 {
		http.Error(w, "Plant not found", http.StatusNotFound)
		return
	}

	w.WriteHeader(http.StatusNoContent)
}

func handleRecords(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
	w.Header().Set("Access-Control-Allow-Headers", "Content-Type")

	if r.Method == "OPTIONS" {
		w.WriteHeader(http.StatusOK)
		return
	}

	switch r.Method {
	case "GET":
		getAllRecords(w, r)
	case "POST":
		createRecord(w, r)
	default:
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
	}
}

func handleRecordsByPlant(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.Header().Set("Access-Control-Allow-Methods", "GET, OPTIONS")
	w.Header().Set("Access-Control-Allow-Headers", "Content-Type")

	if r.Method == "OPTIONS" {
		w.WriteHeader(http.StatusOK)
		return
	}

	if r.Method != "GET" {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	idStr := strings.TrimPrefix(r.URL.Path, "/api/records/")
	plantID, err := strconv.Atoi(idStr)
	if err != nil {
		http.Error(w, "Invalid plant ID", http.StatusBadRequest)
		return
	}

	rows, err := db.Query(`
		SELECT cr.id, cr.plant_id, p.name, cr.operator, cr.action, cr.action_time
		FROM care_records cr
		LEFT JOIN plants p ON cr.plant_id = p.id
		WHERE cr.plant_id = ?
		ORDER BY cr.action_time DESC
	`, plantID)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	defer rows.Close()

	var records []CareRecord
	for rows.Next() {
		var r CareRecord
		err := rows.Scan(&r.ID, &r.PlantID, &r.PlantName, &r.Operator, &r.Action, &r.ActionTime)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		records = append(records, r)
	}

	json.NewEncoder(w).Encode(records)
}

func getAllRecords(w http.ResponseWriter, r *http.Request) {
	rows, err := db.Query(`
		SELECT cr.id, cr.plant_id, p.name, cr.operator, cr.action, cr.action_time
		FROM care_records cr
		LEFT JOIN plants p ON cr.plant_id = p.id
		ORDER BY cr.action_time DESC
		LIMIT 50
	`)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	defer rows.Close()

	var records []CareRecord
	for rows.Next() {
		var r CareRecord
		err := rows.Scan(&r.ID, &r.PlantID, &r.PlantName, &r.Operator, &r.Action, &r.ActionTime)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		records = append(records, r)
	}

	json.NewEncoder(w).Encode(records)
}

func createRecord(w http.ResponseWriter, r *http.Request) {
	var rec CareRecord
	if err := json.NewDecoder(r.Body).Decode(&rec); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	if rec.PlantID <= 0 || rec.Operator == "" || !validActions[rec.Action] {
		http.Error(w, "Invalid input", http.StatusBadRequest)
		return
	}

	var plantExists int
	err := db.QueryRow("SELECT COUNT(*) FROM plants WHERE id = ?", rec.PlantID).Scan(&plantExists)
	if err != nil || plantExists == 0 {
		http.Error(w, "Plant not found", http.StatusNotFound)
		return
	}

	result, err := db.Exec(`
		INSERT INTO care_records (plant_id, operator, action)
		VALUES (?, ?, ?)
	`, rec.PlantID, rec.Operator, rec.Action)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	id, _ := result.LastInsertId()
	rec.ID = int(id)
	rec.ActionTime = time.Now().Format("2006-01-02 15:04:05")

	db.QueryRow("SELECT name FROM plants WHERE id = ?", rec.PlantID).Scan(&rec.PlantName)

	w.WriteHeader(http.StatusCreated)
	json.NewEncoder(w).Encode(rec)
}

func handleReminders(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.Header().Set("Access-Control-Allow-Methods", "GET, OPTIONS")
	w.Header().Set("Access-Control-Allow-Headers", "Content-Type")

	if r.Method == "OPTIONS" {
		w.WriteHeader(http.StatusOK)
		return
	}

	if r.Method != "GET" {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	rows, err := db.Query(`
		SELECT 
			p.id,
			p.name,
			p.location,
			p.water_frequency,
			MAX(CASE WHEN cr.action = '浇水' THEN cr.action_time ELSE NULL END) as last_water_time
		FROM plants p
		LEFT JOIN care_records cr ON p.id = cr.plant_id
		GROUP BY p.id
	`)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	defer rows.Close()

	var reminders []WaterReminder
	now := time.Now()

	for rows.Next() {
		var rem WaterReminder
		var lastWaterTime sql.NullString
		err := rows.Scan(&rem.PlantID, &rem.PlantName, &rem.Location, &rem.WaterFrequency, &lastWaterTime)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}

		if lastWaterTime.Valid {
			rem.LastWaterTime = lastWaterTime.String
			t, err := time.ParseInLocation("2006-01-02 15:04:05", lastWaterTime.String, time.Local)
			if err != nil {
				t, _ = time.Parse("2006-01-02T15:04:05Z", lastWaterTime.String)
			}
			rem.DaysSinceWatered = int(now.Sub(t).Hours() / 24)
		} else {
			rem.LastWaterTime = "从未浇水"
			rem.DaysSinceWatered = 999
		}

		rem.NeedWater = rem.DaysSinceWatered >= rem.WaterFrequency
		reminders = append(reminders, rem)
	}

	json.NewEncoder(w).Encode(reminders)
}

func handleRank(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.Header().Set("Access-Control-Allow-Methods", "GET, OPTIONS")
	w.Header().Set("Access-Control-Allow-Headers", "Content-Type")

	if r.Method == "OPTIONS" {
		w.WriteHeader(http.StatusOK)
		return
	}

	if r.Method != "GET" {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	now := time.Now()
	firstDay := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.Local)
	startStr := firstDay.Format("2006-01-02 15:04:05")

	rows, err := db.Query(`
		SELECT operator, COUNT(*) as count
		FROM care_records
		WHERE action_time >= ?
		GROUP BY operator
		ORDER BY count DESC
		LIMIT 5
	`, startStr)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	defer rows.Close()

	var rank []RankItem
	for rows.Next() {
		var item RankItem
		err := rows.Scan(&item.Operator, &item.Count)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		rank = append(rank, item)
	}

	json.NewEncoder(w).Encode(rank)
}
