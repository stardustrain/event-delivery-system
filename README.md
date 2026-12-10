# event-delivery-system

범용 Go 템플릿에서 시작한 프로젝트다. 코어 모듈은 Go 표준 라이브러리를 사용한다. HTTP와 Redis 연결 예제는 `examples/http-redis`에서 별도 모듈로 실행한다.

## 구성

| 경로 | 역할 |
| --- | --- |
| `go.mod` | 코어 모듈 `example.com/event-delivery-system`, `go 1.27.4` |
| `cmd/example` | 실행 진입점. 구체 구현을 조립한다 |
| `internal/app` | 앱 서비스. 소비자 인터페이스 `Source`로 외부 기능을 호출 |
| `internal/adapter/memory` | `Source`의 메모리 구현 (방어적 복사) |
| `internal/cmd/commentlint` | Go 소스의 주석 금지를 검사하는 stdlib-only 도구 |
| `.golangci.yml` | depguard로 import 경계를 강제 |
| `Taskfile.yml` | `task check` = 포맷 + race 테스트 + lint (주석 검사 포함) |
| `examples/http-redis` | HTTP liveness/readiness + Redis PING 예제 (자체 모듈) |
| `examples/ws-sessions` | 브라우저 WebSocket 세션 등록·조회·정리 예제 (자체 모듈) |

## 코어

진입점이 앱 서비스와 메모리 구현을 연결한다. 앱은 구체 어댑터를 import하지
않고 인터페이스 `Source`만 의존한다(역의존성).

```go
type Source interface {
    Lookup(ctx context.Context, key string) (string, bool, error)
}
func New(source Source) *Service
func (s *Service) Lookup(ctx context.Context, key string) (string, error)
```

실행:

```sh
go run ./cmd/example status      # -> ready
```

검증:

```sh
task check      # gofmt, go test -race ./..., 주석 검사, golangci-lint run ./...
```

`task check`는 CI에서도 같은 타깃을 쓴다. Task와 golangci-lint는 버전 고정
으로 `go run`으로 실행한다(Task `v3.54.0`, golangci-lint `v2.15.0`), 그래서
전역 설치는 필요 없다:

```sh
task check
task verify-config     # golangci-lint 설정 스키마 검증
```

Task가 PATH에 없으면 고정 버전으로 `go run`해서 실행한다:

```sh
go run github.com/go-task/task/v3/cmd/task@v3.54.0 check
```

로컬 설치가 필요하면 고정 버전을 임시 `GOBIN`에 설치한 뒤 그 바이너리를
사용한다. `go env GOBIN`이 비어 있을 수 있으므로 임시 디렉터리를 명시적으로
세팅한다:

```sh
export GOBIN="$(mktemp -d)/bin"
go install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@v2.15.0
go install github.com/go-task/task/v3/cmd/task@v3.54.0
"$GOBIN/task" check GOLANGCI_LINT="$GOBIN/golangci-lint"
"$GOBIN/task" verify-config GOLANGCI_LINT="$GOBIN/golangci-lint"
```

### import 경계

depguard strict 모드로 각 패키지 경로의 허용 import를 제한한다.

- `cmd/example` → `internal/app`, `internal/adapter/memory`
- `internal/app` → 표준 라이브러리만 (어댑터 import 금지)
- `internal/adapter/memory` → 표준 라이브러리만
- `internal/cmd/commentlint` → 표준 라이브러리만

규칙은 서로 겹치지 않는다. 새 패키지 경로를 추가할 때 `.golangci.yml`의
depguard 규칙에 그 경로 전용 `files` glob을 추가한다. depguard는 디렉터리
바로 안의 파일을 `**/*`로 매칭하지 않으므로 단일 레벨 glob
`${config-path}/<dir>/*.go`를 쓰고, 중첩 디렉터리는 `<dir>/*.go`와
`<dir>/<sub>/*.go`를 명시한다. 규칙에 매칭하지 않는 경로는 제한을 받지
않는다.

### 주석 금지 정책

Go 소스(`.go`, 테스트 포함)에는 어떤 주석도 두지 않는다. 라인·블록 주석,
`//go:build`·`//go:generate`·`//go:embed`·`//nolint` 지시어까지 모두
위반이다. `internal/cmd/commentlint`가 소스 루트를 순회해 위반이 있으면
`파일:줄:열`로 출력하고 비영수 종료한다. 문자열·raw 문자열· Rune 리터럴 안에
들어 있는 `//`·`/*`은 주석이 아니므로 통과한다. Git 메타데이터와 프로젝트
루트 밖 의존성은 검사하지 않는다. `task lint`가 이 검사 후 golangci-lint를
실행하므로 `task check`와 CI가 정책을 강제한다.

### 음성 검사

컴파일되는 import 위반도 실패하는지 확인한다. 앱 패키지가 금지된 역참조
(`internal/app` → `internal/adapter/memory`)를 가져도 `go test`는 컴파일되지만
depguard가 실패한다. 제품 트리에 금지 파일을 남기지 않으므로, 매번 고유한
임시 디렉터리에 모듈 전체를 복사해 검사한다:

```sh
work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT
cp -R . "$work/core"
cat > "$work/core/internal/app/violation.go" <<'EOF'
package app

import "example.com/event-delivery-system/internal/adapter/memory"

func Use() *memory.Source { return memory.New(nil) }
EOF
cd "$work/core"
go test ./...                    # 성공 (컴파일 됨)
go run github.com/golangci/golangci-lint/v2/cmd/golangci-lint@v2.15.0 run ./...
                                # 실패: depguard 오류
```

## 예제: HTTP/Redis

`examples/http-redis`는 자체 모듈 `example.com/http-redis-example`이며,
코어와 독립적으로 빌드 및 테스트된다.

- `internal/httpapi` → 표준 라이브러리만. `New(pinger Pinger) http.Handler`
- `internal/adapter/redishealth` → 표준 라이브러리 + go-redis. `Pinger`가
  `httpapi.Pinger`를 암시적으로 만족
- `cmd/server` → `httpapi`, `redishealth`

진입점은 `Close()`로 Redis 연결을 닫고, 신호 기반 graceful shutdown과
`ReadHeaderTimeout`을 적용한다. readiness는 유한한 deadline으로 Redis를
탐침하며, Redis 오류 문자열을 응답에 노출하지 않는다. `compose.yaml`은
버전 고정 이미지 `redis:8.8.4-alpine`를 사용한다.

검증 (데몬 실행 중):

```sh
cd examples/http-redis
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

환경 변수: `ADDR`(기본 `127.0.0.1:8080`), `REDIS_ADDR`(기본
`127.0.0.1:6379`).

## 예제: WebSocket 세션

`examples/ws-sessions`는 자체 모듈 `example.com/ws-sessions-example`이며,
채팅 서버에 로그인한 사용자의 각 탭을 독립 WebSocket으로 등록한다.

- `GET /ws`: 업그레이드 전에 같은 호스트 Origin 확인 후, 구성된 채팅
  서버의 `GET /me`에 세션 쿠키만 전달해 `user_id`를 확인한다. 실패하면
  401로 거절하고 새 항목을 만들지 않는다.
- 소켓마다 고유 `connection_id`를 발급한다(재접속도 새 ID). Redis에는
  `connection_id`와 `eds_instance_id`를 사용자별로 조회되게 저장하고,
  소켓 핸들은 소유 인스턴스 메모리에 둔다.
- 종료·오류·재접속 뒤 늦은 정리는 해당 ID만 정리하며, 소유 인스턴스
  전송 경로에서 소켓 부재를 확인하면 그 ID의 Redis 기록만 삭제한다.
  TTL·하트비트·Pub/Sub는 없다.

구조: `internal/httpapi`(HTTP 진입) → `internal/app`(Origin + 인증
조율) → `internal/session`(레지스트리) + 어댑터
(`chat`, `redis`, `ws`, `origin`).

실행:

```sh
cd examples/ws-sessions
ADDR=127.0.0.1:8080 REDIS_ADDR=127.0.0.1:6379 \
CHAT_BASE_URL=http://127.0.0.1:8081 COOKIE_NAME=session \
EDS_INSTANCE_ID=eds-1 go run ./cmd/server
```

전용 PostgreSQL과 Redis로 WebSocket 연결, 탭 간 격리, 오래된 연결 정리, 서버 종료를 검증한다.
저장소 루트에서 아래 명령을 실행한다. `task integration`은 필요한 환경 변수가 없으면 실패한다.
테스트가 만든 계정은 폐기할 PostgreSQL에 저장되며 Redis 정리는 해당 실행의 연결 ID에만 적용된다.

```sh
docker compose -f examples/ws-sessions/compose.yaml -p eds-it up -d --wait
EDS_IT_REDIS=127.0.0.1:26379 \
EDS_IT_DB='postgres://it:it@127.0.0.1:25432/it?sslmode=disable' \
EDS_IT_CHATSRC="$HOME/workspace/chat-server/server" \
go run github.com/go-task/task/v3/cmd/task@v3.54.0 integration
docker compose -f examples/ws-sessions/compose.yaml -p eds-it down -v
```

`EDS_IT_CHATSRC`는 채팅 서버 소스(`cmd/server`, `migrations` 포함)
경로를 가리킨다. 환경 변수: `ADDR`, `REDIS_ADDR`, `CHAT_BASE_URL`,
`COOKIE_NAME`, `EDS_INSTANCE_ID`.

## 복제 후 변경

- 모듈 경로 변경은 세 군데를 동시에 고친다: (1) 각 `go.mod`의 `module`
  행, (2) Go 소스의 import 경로(예: `cmd/example/main.go`의
  `example.com/event-delivery-system/internal/app`), (3) 두 `.golangci.yml` depguard
  `allow` 목록의 모듈 접두어. 세 곳이 일치해야 빌드와 경계 검사 모두 통한다.
- 필요한 패키지만 가져간다. CLI 프로젝트는 서버/레디니스 계층을, 라이브러리
  프로젝트는 진입점을 빼도 된다.

설계와 결정 근거는 `docs/superpowers/specs/`와 `docs/decisions.md`를
참고한다.
