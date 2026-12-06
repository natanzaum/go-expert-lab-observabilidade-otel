# Desafio: Clima por CEP com Observabilidade

Sistema distribuído em Go composto por dois microsserviços (**Serviço A** e **Serviço B**) que consultam o clima de uma cidade a partir de um CEP. Todo o fluxo é instrumentado com **OpenTelemetry (OTEL)** e visualizado no **Zipkin** (Distributed Tracing).

## Arquitetura

```
Cliente -> Serviço A (input) -> Serviço B (orquestração) -> ViaCEP + WeatherAPI
                    \                    /
                     \-> OTEL Collector -> Zipkin
```

- **Serviço A** (`servico-a`): recebe a requisição do usuário, valida o CEP e encaminha para o Serviço B.
- **Serviço B** (`servico-b`): consulta o ViaCEP (localidade) e a WeatherAPI (temperatura) e devolve as temperaturas convertidas.
- **OTEL Collector**: recebe os traços via OTLP e os exporta para o Zipkin.
- **Zipkin**: visualização dos traços.

## Como executar

```bash
docker compose up --build
```

Isso sobe os quatro serviços: `servico-a`, `servico-b`, `otel-collector` e `zipkin`.

> **Chave da WeatherAPI**: copie o arquivo `.env.example` para `.env` e preencha com a sua chave:
>
> ```bash
> cp .env.example .env
> # edite .env e defina WEATHERAPI_KEY=sua_chave
> ```
>
> O `.env` não é versionado (está no `.gitignore`). Sem a chave, as consultas de temperatura falham.

## Como fazer a requisição (Serviço A)

O Serviço A expõe um endpoint `POST` na porta **8085** (host):

```bash
curl -X POST http://localhost:8085 \
  -H "Content-Type: application/json" \
  -d '{"cep": "29902555"}'
```

### Payload de entrada

```json
{
  "cep": "29902555"
}
```

### Respostas

Sucesso — `200 OK`:

```json
{
  "city": "São Paulo",
  "temp_C": 28.5,
  "temp_F": 83.3,
  "temp_K": 301.65
}
```

| Status | Mensagem              | Quando ocorre                                  |
|--------|-----------------------|------------------------------------------------|
| 422    | `invalid zipcode`     | CEP com formato inválido (não tem 8 dígitos)   |
| 404    | `can not find zipcode`| CEP válido, porém não encontrado               |

## Como visualizar os traços (Zipkin)

1. Abra o Zipkin em: <http://localhost:9411>
2. Clique em **Find Traces** (ou busque pela service name `servico-a`).
3. Selecione um trace para ver o fluxo completo:

```
Request -> servico-a -> servico-b -> BuscaDadosCep (span manual)
                                  -> BuscaDadosCidade (span manual)
```

### Spans criados

- **Span de servidor (automático)**: `servico-a` e `servico-b` (via `otelhttp`).
- **Spans manuais (Serviço B)**:
  - `BuscaDadosCep` — tempo de resposta da API de localização (ViaCEP).
  - `BuscaDadosCidade` — tempo de resposta da API de clima (WeatherAPI).

## Variáveis de ambiente

| Variável                  | Serviço   | Descrição                                         |
|---------------------------|-----------|---------------------------------------------------|
| `OTEL_COLLECTOR_ENDPOINT` | A e B     | Endpoint do OTEL Collector (padrão `otel-collector:4318`) |
| `SERVICE_B_URL`           | A         | URL do Serviço B (padrão `http://servico-b:8081`) |
| `WEATHERAPI_KEY`          | B         | Chave da WeatherAPI                               |

## Fórmulas de conversão

- Fahrenheit: `F = C × 1.8 + 32`
- Kelvin: `K = C + 273.15`