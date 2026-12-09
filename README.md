# amaz-mcp

Servidor MCP local em Go para os dados de relógios **Amazfit** (testado no Bip Max) via nuvem Zepp, com um
**diário de treino e nutrição** e uma **biblioteca de exercícios ilustrada**. Feito para transformar um agente
(Hermes, Claude etc.) em personal trainer: sono, FC, HRV, prontidão, PAI e treinos do relógio, mais refeições,
suplementos, séries da academia e medidas registradas pelo próprio usuário.

- **Local, stdio**: sem porta aberta e sem servidor de terceiros. Conexões de saída: API da Zepp e, só quando uma
  imagem de exercício é pedida, o GitHub (fotos da free-exercise-db).
- **Zepp somente leitura**: nunca escreve na sua conta Zepp. Os dados do relógio ficam só em memória
  (5 min para a última semana, 1 h para períodos mais antigos); em disco fica só o token (`~/.amaz-mcp/token.json`, 0600).
- **Diário local**: o que você registra (refeições, suplementos, academia, medidas, check-ins) fica em
  `~/.amaz-mcp/fit.db` (SQLite, 0600). Nada disso vai para a Zepp ou para outro lugar.
- **Protege a conta**: uma única tentativa de login. Se a senha for rejeitada, novas tentativas ficam
  bloqueadas por 6 h (a Zepp bloqueia a conta após 10 falhas).
- **Não desloga o celular**: registra o token como o cliente antigo Mi Fit, não como o app Zepp.
- **Privacidade**: nunca retorna GPS, chave de pareamento Bluetooth, MAC, serial ou dados de identificação.

> Não oficial. Não é afiliado à Zepp/Huami/Amazfit. A API privada pode mudar sem aviso. Não é aconselhamento médico.

## Ferramentas

| Ferramenta | Descrição |
|---|---|
| `amaz_auth_status` | Testa o login: validade do token, região, fuso. |
| `amaz_period_summary` | Visão geral de um período: passos, sono, FC repouso, treinos por esporte, prontidão, HRV. |
| `amaz_daily_summary` | Passos, distância, calorias, períodos de atividade e FC por dia; passos por hora (opcional). |
| `amaz_sleep` | Sono por noite: fases, score, FC de repouso, horários, latência, eficiência, cochilos. |
| `amaz_heart_rate` | FC minuto a minuto de um dia, agregada em blocos (padrão 15 min). |
| `amaz_list_workouts` | Treinos (todos os esportes) com pace, FC, zonas, efeito de treino, carga, séries. |
| `amaz_workout_detail` | Parciais por km, voltas/séries, pausas, séries de FC e velocidade (sem GPS). |
| `amaz_health_metrics` | Série + tendência: `readiness`, `hrv`, `resting_heart_rate`, `pai`, `daily_goals`, `body_charge`. |
| `amaz_profile` | Altura, peso, idade, mão de uso, relógios pareados (modelo, firmware, último sync). |

### Diário (`fit_*`)

| Ferramenta | Descrição |
|---|---|
| `fit_settings` | Perfil para os cálculos (sexo, nascimento, altura, objetivo, ritmo de peso) e metas diárias (kcal, macros, fibra, água). |
| `fit_log_meal` | Registra uma refeição (texto ou foto estimada, ou alimentos da biblioteca); devolve o que falta das metas do dia. |
| `fit_foods` | Biblioteca pessoal de alimentos com valores exatos (rótulos, receitas), por 100 g ou por porção. |
| `fit_supplements` / `fit_log_supplement` | Stack de suplementos (dose, horário, frequência) e doses tomadas; status do dia (tomado/pendente). |
| `fit_log_strength` | Sessão de academia (séries, reps, kg, RIR); compara com a última vez, calcula volume, e1RM e recordes. |
| `fit_exercise_history` | Histórico de um exercício para progressão; lista e unifica nomes. |
| `fit_log_body` / `fit_log_checkin` | Peso e medidas (tendência de 28 dias); água, energia, dor, estresse, sono percebido. |
| `fit_day` | O dia inteiro: diário + relógio (passos, kcal ativas, treinos, sono, prontidão) e balanço energético estimado. |
| `fit_report` | Período: aderência à dieta e aos suplementos, séries por músculo/semana, recordes, tendência de peso, **TDEE adaptativo**. |
| `fit_delete` | Apaga um registro. |

### Biblioteca de exercícios (`lib_*`)

| Ferramenta | Descrição |
|---|---|
| `lib_exercise_search` | ~870 exercícios da [free-exercise-db](https://github.com/yuhonas/free-exercise-db) (domínio público), busca em português ou inglês por nome, músculo, equipamento, nível. |
| `lib_exercise_detail` | Instruções, músculos e imagens de referência: fotos de início/fim, JPG lado a lado e GIF animado gerados localmente (cache em `~/.amaz-mcp/exercises`). No Hermes, `MEDIA:/caminho` envia a imagem no Telegram. |

## Configuração

Variáveis de ambiente, ou um arquivo `KEY=VALUE` passado com `--env-file` (veja `deploy/env.example`):

| Variável | Padrão | |
|---|---|---|
| `ZEPP_EMAIL` / `ZEPP_PASSWORD` | obrigatórias | A conta precisa entrar com e-mail e senha (login com Apple/Google não funciona). |
| `ZEPP_TIMEZONE` | fuso do sistema | Ex.: `America/Sao_Paulo`. |
| `ZEPP_COUNTRY` | `US` | Usado só no login; a região real vem da resposta da Zepp. |
| `ZEPP_TOKEN_CACHE` | `~/.amaz-mcp` | Pasta do cache do token, ou `off`. |
| `ZEPP_RESPONSE_CACHE` | ligado | `off` desliga o cache em memória. |
| `ZEPP_MIN_REQUEST_INTERVAL` | `0.35` | Segundos entre requisições. |
| `AMAZ_FIT_DB` | `~/.amaz-mcp/fit.db` | Arquivo do diário, ou `off` (desliga `fit_*` e `lib_*`). |
| `AMAZ_EXERCISE_CACHE` | `~/.amaz-mcp/exercises` | Cache das imagens de exercícios, ou `off` (desliga `lib_*`). |

## Build

```sh
go build -o amaz-mcp ./cmd/amaz-mcp
GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o dist/amaz-mcp ./cmd/amaz-mcp
go test ./...
```

Teste o login uma vez: `amaz-mcp --env-file ./env check`.

Cópia do diário (o instalador agenda uma por dia): `amaz-mcp --env-file ./env fit-backup /caminho/backups 14`.

## Uso

**Hermes Agent** (`~/.hermes/config.yaml`):

```yaml
mcp_servers:
  amaz:
    command: /usr/local/bin/amaz-mcp
    args: ["--env-file", "/home/hermes/.config/amaz-mcp/env"]
    timeout: 180
```

A skill de personal trainer (treino, dieta, suplementação, fotos de refeições e de exercícios) está em
[`hermes-skill/coach-amazfit`](hermes-skill/coach-amazfit/SKILL.md), com material de apoio em `references/`.
O instalador para um Hermes nativo, [`deploy/install-hermes.sh`](deploy/install-hermes.sh), instala o binário e a
skill, agenda o backup diário do diário, reinicia o gateway e cria três mensagens automáticas no Telegram
(bom dia 07:00, fechamento do dia 21:30, revisão semanal domingo 19:00; `SKIP_CRON=1` para não criar).

**Claude Code**: `claude mcp add amaz -s user -- /caminho/amaz-mcp --env-file /caminho/env`

## Créditos

O protocolo e as regras de decodificação foram portados do [zepp-mcp](https://github.com/DhavalBhimani44/zepp-mcp)
(MIT), com ajuda do [huami-token](https://codeberg.org/argrento/huami-token) (MIT). Exercícios e imagens:
[free-exercise-db](https://github.com/yuhonas/free-exercise-db) (Unlicense). Veja [NOTICE](NOTICE).
