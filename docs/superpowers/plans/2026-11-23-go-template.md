# 범용 Go 템플릿 Implementation Plan

> OpenCode의 Qwen이 아래 순서로 구현한다. Louis가 결과를 독립 검증한다.

**Goal** · 여러 유형의 Go 프로젝트에 복사해 사용할 코어와 선택형 Docker·Redis 연결 예제를 만든다.

**Architecture** · 코어의 실행 진입점이 앱 서비스와 메모리 구현을 연결한다. 코어와 HTTP·Redis 예제는 독립 Go 모듈이다. 각 모듈의 import 허용 목록은 소스 패키지의 역할을 기준으로 적용한다.

**Tech Stack** · Go 1.27.4, 표준 라이브러리, golangci-lint v2.15.0, Docker Compose, Redis 공식 이미지, go-redis v9.23.0.

**Spec** · [범용 Go 템플릿 설계](../specs/2026-11-23-go-template-design.md).

## 제약

- 코어 모듈은 `example.com/event-delivery-system`, 인프라 예제는 `example.com/http-redis-example`을 예시 경로로 쓴다. 둘 다 `go 1.27.4`를 선언한다. 코어 `go.mod`에 외부 런타임 또는 검사 도구 모듈을 추가하지 않는다.
- 기존 파일을 덮어쓰지 않는다. Git 초기화, 원격 등록, 푸시와 글로벌 도구 설치는 범위 밖이다. 도구 다운로드가 필요하면 모듈 캐시 또는 임시 위치를 사용한다.
- 운영 전용 배포 설정과 제품 기능을 추가하지 않는다. Compose는 로컬 개발 예제다.

## 먼저 확인할 실패 경로

- 잘못된 인자, 존재하지 않는 키 및 의존성 오류는 호출자에서 구별할 수 있다.
- 취소된 context가 의존성에 전달되고 오류 체인을 통해 확인된다.
- 문법과 타입이 정상인 레이어 역참조가 depguard에서 검출된다.
- 코어 검사는 Redis와 Docker를 요구하지 않는다.
- Redis가 응답하지 않으면 readiness는 503이고 liveness는 200이다.

## 1. 범용 코어

**파일** · `go.mod`, `cmd/example/main.go`, `cmd/example/main_test.go`, `internal/app/service.go`, `internal/app/service_test.go`, `internal/adapter/memory/source.go`.

**인터페이스** · 앱에서 `type Source interface { Lookup(context.Context, string) (string, bool, error) }`, `func New(source Source) *Service`, `func (s *Service) Lookup(ctx context.Context, key string) (string, error)`를 정의한다. 메모리 어댑터의 `New(values map[string]string) *Source`는 방어적 복사를 하고 앱 인터페이스를 암시적으로 만족한다. 실행 진입점은 `run(ctx context.Context, args []string, stdout io.Writer) error`로 테스트한다.

- [ ] `internal/app`과 같은 패키지의 `TestLookup`에 정상 값, 없는 키(`errors.Is(err, ErrNotFound)`), 빈 키(`ErrEmptyKey`), 대역의 오류와 취소를 추가한다. 대역은 전달된 context를 관찰한다. `TestRun`에서 `status`가 `ready\n`을 출력하고 잘못된 인자는 오류를 반환하는지 검사한다.
- [ ] 구현 전 이 테스트가 실패하는지 확인한다.
- [ ] 위 인터페이스를 구현한다. 실패 원인을 래핑할 때 `%w`를 사용한다. 명령은 `status`에 `ready`를 반환하는 메모리 소스를 주입한다.
- [ ] `go test -race ./...`와 `go run ./cmd/example status`를 실행한다. 출력은 `ready`여야 한다.

## 2. import 경계와 공통 검사 명령

**파일** · `.golangci.yml`, `Taskfile.yml`, 필요 시 코드가 아닌 검사 절차를 문서화한다.

**허용 방향** · `cmd/example` → `internal/app`, `internal/adapter/memory`. 앱과 메모리 어댑터는 표준 라이브러리를 사용한다. 앱은 어댑터를 import하지 않는다. 알려진 각 경로의 규칙은 서로 겹치지 않게 설정한다. 새 경로를 추가할 때 import 정책을 명시하는 절차를 안내한다.

- [ ] v2 설정으로 명시적인 linters 집합을 구성한다. 적어도 depguard(strict), errcheck, govet, staticcheck를 사용한다. production과 test 소스에 import 경계가 적용되게 하고, 설정 기준 경로를 일관되게 사용한다.
- [ ] `task check` 하나로 포맷 검사, race 테스트와 lint를 실행한다. golangci-lint의 버전을 고정하고, 도구 설치 또는 호출 명령을 문서화한다. CI 환경에서도 같은 타깃을 쓸 수 있게 한다. 전역 도구는 쓰지 않고 Task(`v3.54.0`), golangci-lint(`v2.15.0`)를 `go run`으로 실행하며, 로컬 설치는 임시 `GOBIN`에 둔 뒤 Taskfile 변수로 덮어쓴다.
- [ ] `task verify-config`와 `task check`가 성공하는지 확인한다.
- [ ] 별도 임시 복사본의 앱 패키지에서 메모리 어댑터를 import하고 타입을 사용한다. `go test ./...`는 성공하고, golangci-lint는 `depguard` 오류와 금지 경로로 실패해야 한다. 제품 트리에 의도적으로 실패하는 파일을 남기지 않는다.
- [ ] Go 소스 주석을 금지한다. `internal/cmd/commentlint`가 소스 루트를 순회해 라인·블록·지시어(`//go:build` 등)를 검출하고 위반 시 비영수 종료하며, `task lint`가 golangci-lint 전에 실행한다.

## 3. 선택형 HTTP·Redis 예제

**파일** · `examples/http-redis/{go.mod,go.sum,Dockerfile,compose.yaml,.dockerignore,README.md}`, `examples/http-redis/cmd/server/main.go`, `examples/http-redis/internal/httpapi/{handler.go,handler_test.go}`, `examples/http-redis/internal/adapter/redishealth/pinger.go`. 예제에 자체 `.golangci.yml` 설정을 둔다. 규칙은 server → httpapi 및 redishealth, httpapi → 표준 라이브러리, redishealth → 표준 라이브러리 및 go-redis다.

**인터페이스** · `httpapi.New(pinger Pinger) http.Handler`, `type Pinger interface { Ping(context.Context) error }`. Redis 어댑터는 `New(addr string) *Pinger`에서 Redis 클라이언트를 생성하고, `Ping(ctx context.Context) error`는 `client.Ping(ctx).Err()`를 반환한다. Redis 클라이언트가 context 타임아웃을 적용하도록 설정한다. 진입점은 `Close() error`를 호출해 연결을 닫는다.

- [ ] `httptest`로 `GET /livez` 200(검사 호출 없음), `GET /readyz` 200(성공), 503(실패)을 작성하고 구현 전 실패를 확인한다. 준비 상태 검사의 context에 유한한 deadline이 설정되는지 검증한다.
- [ ] 표준 `net/http`로 라우팅, 제한된 readiness 타임아웃, `ReadHeaderTimeout`과 신호 기반 graceful shutdown을 구현한다. 응답에 Redis 오류 문자열을 노출하지 않는다. 로컬 실행용 환경 변수와 기본값을 문서화한다.
- [ ] Dockerfile은 검증된 버전 태그의 Go 빌더와 non-root 런타임의 멀티스테이지 빌드로 구성한다. Compose는 현재 공식 안정 Redis 이미지와 PING healthcheck를 사용한다. 앱 포트만 호스트 루프백에 게시하고, Redis는 내부 네트워크에 둔다. 지원되는 이미지 태그를 확인한 뒤 고정한다.
- [ ] 예제 경로에서 `go test -race ./...`, `go vet ./...`, 예제용 `golangci-lint run ./...`, `docker compose config --quiet`를 실행한다. 데몬이 실행 중이면 Compose 시작, 두 엔드포인트의 200, Redis 중단 시 503/200, 생성한 테스트 리소스 정리까지 점검한다. 데몬이 없으면 진행한 검사와 미실행 항목을 보고한다.

## 4. 재사용 문서와 검증 자료

**파일** · `README.md`, `docs/decisions.md`, 이 계획 및 설계 문서.

- [ ] CLI, 라이브러리, 배치, 서비스가 필요한 패키지만 가져가는 법과 모듈 경로 변경 시 Go import와 lint 허용 목록의 변경 위치를 설명한다. 코어와 예제 실행 및 검사를 각각 복사 가능한 명령으로 보여준다.
- [ ] 아래 출처에 근거한 선택과 대안의 비용을 기록한다. 필요 없는 계층, 범용 DI 컨테이너, 불필요한 상시 모킹 도구를 도입하지 않는 근거와, 테스트에서 fake, race detector, fuzzing, synctest를 각각 쓸 조건을 구분한다. 채팅 확장 참고로 Redis Pub/Sub의 at-most-once와 Redis 세션 메타데이터 및 프로세스 내 연결의 책임을 기록한다.
- [ ] 최종 코드의 두 모듈, 실제 실행 명령, 음성 테스트와 Docker 결과를 보고한다. 코디네이터가 다시 실행할 수 있는 정확한 명령을 포함한다.

### 1차 출처

- [Go 1.27.4 릴리스 이력](https://go.dev/doc/devel/release#go1.27.0), [Go 도구체인](https://go.dev/doc/toolchain), [Go 모듈 구성](https://go.dev/doc/modules/layout)
- [Go 인터페이스 지침](https://go.dev/wiki/CodeReviewComments#interfaces), [Context 지침](https://go.dev/blog/context-and-structs), [Go import 문법](https://go.dev/ref/spec#Import_declarations)
- [depguard 구성](https://golangci-lint.run/docs/linters/configuration/#depguard), [Golangci-lint 버전 고정](https://golangci-lint.run/docs/welcome/install/ci/), [변경 이력](https://golangci-lint.run/docs/product/changelog/)
- [Go testing](https://pkg.go.dev/testing), [Race detector](https://go.dev/doc/articles/race_detector), [Fuzzing](https://go.dev/doc/security/fuzz/), [Synctest](https://pkg.go.dev/testing/synctest), [Go 취약점 검사](https://go.dev/doc/security/vuln/)
- [go-redis](https://redis.io/docs/latest/develop/clients/go/), [Redis Pub/Sub 보장](https://redis.io/docs/latest/develop/pubsub/#delivery-semantics), [Compose 시작 조건](https://docs.docker.com/compose/how-tos/startup-order/), [Docker 멀티스테이지 빌드](https://docs.docker.com/build/building/multi-stage/)

