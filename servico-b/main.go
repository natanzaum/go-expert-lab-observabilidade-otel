package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"

	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracehttp"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/sdk/resource"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	semconv "go.opentelemetry.io/otel/semconv/v1.17.0"
)

const CEPAPIURL = "https://viacep.com.br/ws/"

var (
	// tracer usado para criar os spans manuais do Serviço B.
	tracer = otel.Tracer("servico-b")

	// WeatherAPI key via variável de ambiente (não versionar a chave).
	weatherAPIKey = os.Getenv("WEATHERAPI_KEY")
)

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
			semconv.ServiceName("servico-b"),
		)),
	)
	otel.SetTracerProvider(tracerProvider)

	// propagador W3C: extrai o contexto de trace vindo do Serviço A.
	otel.SetTextMapPropagator(propagation.NewCompositeTextMapPropagator(
		propagation.TraceContext{},
		propagation.Baggage{},
	))

	// handler instrumentado: cria o span do servidor (Serviço A -> Serviço B)
	// e extrai o tracecontext propagado por A.
	handler := otelhttp.NewHandler(http.HandlerFunc(BuscaDadosClima), "servico-b")

	mux := http.NewServeMux()
	mux.Handle("/", handler)

	log.Printf("Servidor rodando em: http://localhost:8081")
	log.Fatal(http.ListenAndServe(":8081", mux))
}

func BuscaDadosClima(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	cep := r.URL.Query().Get("cep")
	if cep == "" {
		http.Error(w, "empty zipcode", http.StatusBadRequest)
		return
	}

	if ok, _ := regexp.MatchString(`^\d{8}$`, cep); !ok {
		http.Error(w, "invalid zipcode", http.StatusUnprocessableEntity)
		return
	}

	log.Printf("Data received for CEP: %s", cep)

	cidade, err := BuscaDadosCep(r.Context(), cep)
	if err != nil {
		if strings.Contains(err.Error(), "404") {
			http.Error(w, "can not find zipcode", http.StatusNotFound)
			return
		}

		http.Error(w, "CEP API error", http.StatusInternalServerError)
		return
	}

	log.Printf("Cidade: %s", cidade)

	tempC, err := BuscaDadosCidade(r.Context(), cidade)
	if err != nil {
		http.Error(w, "Weather API error", http.StatusInternalServerError)
		return
	}

	tempCFloat, _ := strconv.ParseFloat(tempC, 64)

	json.NewEncoder(w).Encode(map[string]interface{}{
		"city":   cidade,
		"temp_C": tempCFloat,
		"temp_F": (tempCFloat * 1.8) + 32,
		"temp_K": tempCFloat + 273.15,
	})
}

// BuscaDadosCep consulta o ViaCEP. Span manual mede o tempo da busca de CEP.
func BuscaDadosCep(ctx context.Context, cep string) (string, error) {
	ctx, span := tracer.Start(ctx, "BuscaDadosCep")
	defer span.End()

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodGet, CEPAPIURL+cep+"/json/", nil)
	if err != nil {
		return "", err
	}
	resp, err := http.DefaultClient.Do(httpReq)
	if err != nil {
		return "", err
	}

	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", err
	}

	var result map[string]interface{}
	err = json.Unmarshal(body, &result)
	if err != nil {
		return "", err
	}

	cidade, ok := result["localidade"].(string)
	if !ok {
		return "", fmt.Errorf("404")
	}

	return cidade, nil
}

// BuscaDadosCidade consulta a WeatherAPI. Span manual mede o tempo da busca de temperatura.
func BuscaDadosCidade(ctx context.Context, cidade string) (string, error) {
	ctx, span := tracer.Start(ctx, "BuscaDadosCidade")
	defer span.End()

	weatherURL, err := url.Parse("https://api.weatherapi.com/v1/current.json")
	if err != nil {
		return "", err
	}
	query := weatherURL.Query()
	query.Set("key", weatherAPIKey)
	query.Set("q", cidade)
	weatherURL.RawQuery = query.Encode()

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodGet, weatherURL.String(), nil)
	if err != nil {
		return "", err
	}

	resp, err := http.DefaultClient.Do(httpReq)
	if err != nil {
		return "", err
	}

	defer resp.Body.Close()

	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		return "", fmt.Errorf("Weather API returned HTTP %d", resp.StatusCode)
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", err
	}

	var result map[string]interface{}
	err = json.Unmarshal(body, &result)
	if err != nil {
		return "", err
	}

	current, ok := result["current"].(map[string]interface{})
	if !ok {
		return "", fmt.Errorf("temperature not found")
	}
	tempC, ok := current["temp_c"].(float64)
	if !ok {
		return "", fmt.Errorf("temperature not found")
	}

	log.Printf("Temperature found: %v", tempC)
	return fmt.Sprintf("%.2f", tempC), nil
}