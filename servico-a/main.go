package main

import (
	"context"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"os"

	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracehttp"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/sdk/resource"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	semconv "go.opentelemetry.io/otel/semconv/v1.17.0"
)

// cliente HTTP instrumentado: injeta o contexto de trace (propagação W3C)
// em todas as requisições que saem do Serviço A.
var httpClient = &http.Client{
	Transport: otelhttp.NewTransport(http.DefaultTransport),
}

func main() {
	ctx := context.Background()

	// endpoint do OTEL Collector (default do docker-compose).
	collectorEndpoint := os.Getenv("OTEL_COLLECTOR_ENDPOINT")
	if collectorEndpoint == "" {
		collectorEndpoint = "otel-collector:4318"
	}

	traceExporter, err := otlptracehttp.New(ctx,
		otlptracehttp.WithInsecure(),
		otlptracehttp.WithEndpoint(collectorEndpoint),
	)
	if err != nil {
		log.Fatalf("Error creating trace exporter: %v", err)
	}

	tracerProvider := sdktrace.NewTracerProvider(
		sdktrace.WithBatcher(traceExporter),
		sdktrace.WithResource(resource.NewWithAttributes(
			semconv.SchemaURL,
			semconv.ServiceName("servico-a"),
		)),
	)
	otel.SetTracerProvider(tracerProvider)

	// propagador W3C: garante que o tracecontext viaje de A para B.
	otel.SetTextMapPropagator(propagation.NewCompositeTextMapPropagator(
		propagation.TraceContext{},
		propagation.Baggage{},
	))

	// handler instrumentado: cria o span do servidor (Request -> Serviço A).
	handler := otelhttp.NewHandler(http.HandlerFunc(BuscaCep), "servico-a")

	mux := http.NewServeMux()
	mux.Handle("/", handler)

	log.Printf("Servidor rodando em: http://localhost:8080")
	log.Fatal(http.ListenAndServe(":8080", mux))
}

func BuscaCep(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Método não permitido. Use POST", http.StatusMethodNotAllowed)
		return
	}

	var req struct {
		Cep string `json:"cep"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "Dados inválidos", http.StatusBadRequest)
		return
	}
	cep := req.Cep

	// validação: CEP precisa ser string com exatamente 8 dígitos.
	if len(cep) != 8 {
		http.Error(w, "invalid zipcode", http.StatusUnprocessableEntity)
		return
	}

	// endereço do Serviço B (default do docker-compose).
	serviceBURL := os.Getenv("SERVICE_B_URL")
	if serviceBURL == "" {
		serviceBURL = "http://servico-b:8081"
	}

	// http.NewRequestWithContext + cliente instrumentado => propaga o trace.
	httpReq, err := http.NewRequestWithContext(r.Context(), http.MethodGet, serviceBURL+"/?cep="+cep, nil)
	if err != nil {
		http.Error(w, "Error creating request", http.StatusInternalServerError)
		return
	}

	resp, err := httpClient.Do(httpReq)
	if err != nil {
		http.Error(w, "Error calling service B", http.StatusInternalServerError)
		return
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		http.Error(w, "Error reading response", http.StatusInternalServerError)
		return
	}

	// repassa o status e o corpo do Serviço B (200, 404, 422...).
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(resp.StatusCode)
	if resp.StatusCode == http.StatusOK {
		var result map[string]interface{}
		if err := json.Unmarshal(body, &result); err != nil {
			http.Error(w, "Error parsing response", http.StatusInternalServerError)
			return
		}
		json.NewEncoder(w).Encode(result)
	}
}