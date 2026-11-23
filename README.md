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

## 복제 후 변경

- 모듈 경로 변경은 세 군데를 동시에 고친다: (1) 각 `go.mod`의 `module`
  행, (2) Go 소스의 import 경로(예: `cmd/example/main.go`의
  `example.com/event-delivery-system/internal/app`), (3) 두 `.golangci.yml` depguard
  `allow` 목록의 모듈 접두어. 세 곳이 일치해야 빌드와 경계 검사 모두 통한다.
- 필요한 패키지만 가져간다. CLI 프로젝트는 서버/레디니스 계층을, 라이브러리
  프로젝트는 진입점을 빼도 된다.

설계와 결정 근거는 `docs/superpowers/specs/`와 `docs/decisions.md`를
참고한다.
