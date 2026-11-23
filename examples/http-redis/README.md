# HTTP/Redis 예제

HTTP liveness/readiness 엔드포인트와 Redis PING을 보여주는 독립 모듈이다.
코어(`example.com/event-delivery-system`)와 별도로 빌드 및 테스트된다.

## 구성

| 경로 | 허용 import |
| --- | --- |
| `cmd/server` | `internal/httpapi`, `internal/adapter/redishealth` |
| `internal/httpapi` | 표준 라이브러리 |
| `internal/adapter/redishealth` | 표준 라이브러리, `github.com/redis/go-redis/v9` |

`httpapi.New(pinger Pinger) http.Handler`는 `GET /livez`(의존성 탐침 없음,
200)와 `GET /readyz`(Redis PING, 성공 200/실패 503)를 제공한다. readiness
는 유한한 deadline으로 Redis를 탐침하며 오류 문자열을 노출하지 않는다.

## 실행

```sh
go test -race ./...
go vet ./...
go run github.com/golangci/golangci-lint/v2/cmd/golangci-lint@v2.15.0 run ./...
docker compose config --quiet
docker compose up --build -d
curl -s -o /dev/null -w '%{http_code}\n' http://127.0.0.1:8080/livez   # 200
curl -s -o /dev/null -w '%{http_code}\n' http://127.0.0.1:8080/readyz  # 200
docker compose stop redis
curl -s -o /dev/null -w '%{http_code}\n' http://127.0.0.1:8080/readyz  # 503
curl -s -o /dev/null -w '%{http_code}\n' http://127.0.0.1:8080/livez   # 200
docker compose down -v
```

Redis 이미지는 `redis:8.8.4-alpine`로 고정한다.

환경 변수: `ADDR`(기본 `127.0.0.1:8080`), `REDIS_ADDR`(기본
`127.0.0.1:6379`).
