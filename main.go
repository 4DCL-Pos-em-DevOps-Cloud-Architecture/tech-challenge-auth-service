package main

import (
	"context"
	"database/sql"
	"errors"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"github.com/exaring/otelpgx"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/joho/godotenv"
)

const serviceName = "auth-service"

// App struct (para injeção de dependência)
type App struct {
	DB        *sql.DB
	MasterKey string
}

func main() {
	// Carrega o .env para desenvolvimento local. Em produção, isso não fará nada.
	_ = godotenv.Load()
	telemetryShutdown, err := initTelemetry(context.Background(), serviceName)
	if err != nil {
		log.Fatalf("falha ao inicializar OpenTelemetry: %v", err)
	}

	// --- Configuração ---
	port := os.Getenv("PORT")
	if port == "" {
		port = "8001" // Porta padrão
	}
	portNumber, err := strconv.Atoi(port)
	if err != nil || portNumber < 1 || portNumber > 65535 {
		log.Fatal("PORT inválida")
	}
	port = strconv.Itoa(portNumber)

	databaseURL := os.Getenv("DATABASE_URL")
	if databaseURL == "" {
		log.Fatal("DATABASE_URL deve ser definida")
	}

	masterKey := os.Getenv("MASTER_KEY")
	if masterKey == "" {
		log.Fatal("MASTER_KEY deve ser definida")
	}

	// --- Conexão com o Banco ---
	db, err := connectDB(databaseURL)
	if err != nil {
		log.Fatal("Não foi possível conectar ao banco de dados")
	}
	defer db.Close()

	app := &App{
		DB:        db,
		MasterKey: masterKey,
	}

	// --- Rotas da API ---
	mux := http.NewServeMux()
	mux.HandleFunc("/health", app.healthHandler)

	// Endpoint público para validar uma chave
	if os.Getenv("CHAOS_ENABLED") == "true" {
		mux.Handle("/validate", chaosMiddleware(http.HandlerFunc(app.validateKeyHandler)))
		mux.Handle("POST /chaos/on", app.masterKeyAuthMiddleware(http.HandlerFunc(chaosOnHandler)))
	} else {
		mux.HandleFunc("/validate", app.validateKeyHandler)
	}

	// Endpoints de "admin" para criar/gerenciar chaves
	// Eles são protegidos pelo middleware de autenticação
	mux.Handle("/admin/keys", app.masterKeyAuthMiddleware(http.HandlerFunc(app.createKeyHandler)))

	log.Printf("Serviço de Autenticação (Go) rodando na porta %s", safeLogValue(port))
	server := &http.Server{
		Addr:              ":" + port,
		Handler:           telemetryHTTPHandler(mux, serviceName),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      10 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	// Encerramento gracioso: no SIGTERM (ex.: rollout restart) termina as
	// requisições em andamento e envia os últimos spans/métricas antes de sair.
	stopCtx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	serverErr := make(chan error, 1)
	go func() { serverErr <- server.ListenAndServe() }()

	select {
	case err := <-serverErr:
		if !errors.Is(err, http.ErrServerClosed) {
			log.Printf("Servidor HTTP encerrado com erro: %s", safeLogValue(err.Error()))
		}
	case <-stopCtx.Done():
		log.Println("Sinal de encerramento recebido, finalizando...")
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := server.Shutdown(shutdownCtx); err != nil {
		log.Printf("Erro ao encerrar o servidor HTTP: %s", safeLogValue(err.Error()))
	}
	if err := telemetryShutdown(shutdownCtx); err != nil {
		log.Printf("Erro ao encerrar OpenTelemetry: %s", safeLogValue(err.Error()))
	}
}

// connectDB inicializa e testa a conexão com o PostgreSQL.
// O tracer do otelpgx gera um span para cada query (filho do span da requisição).
func connectDB(databaseURL string) (*sql.DB, error) {
	config, err := pgx.ParseConfig(databaseURL)
	if err != nil {
		return nil, err
	}
	config.Tracer = otelpgx.NewTracer()
	db := stdlib.OpenDB(*config)

	if err = db.Ping(); err != nil {
		return nil, err
	}

	log.Println("Conectado ao PostgreSQL com sucesso!")
	return db, nil
}
