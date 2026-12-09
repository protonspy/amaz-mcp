# Scheduled routines (Hermes cron jobs)

The jobs run with this skill loaded and a short prompt. Common rules:
- Short phone message in Brazilian Portuguese: at most ~12 lines, lists, no tables, numbers with units.
- If the watch returns a login error, use only the diary, say in one line that the watch has no data, do not retry.
- If `fit_settings` is empty (no onboarding yet), reply only with a short invitation:
  "Quer montar seu plano de treino e dieta? Me responda 'vamos começar'."
- Never invent data: a day without entries is "sem registro".

## Morning ("Bom dia")

1. `fit_day` for today (last night's sleep, readiness, HRV) + `amaz_health_metrics resting_heart_rate` 14 days.
2. Read `plano.md`: which session is today.
3. Format:
   - Line 1: traffic light (🟢/🟡/🔴) + sleep (h and score) + readiness + resting HR vs average.
   - Today's session (adjusted by the traffic light): session name and 3–6 exercises with sets×reps and target load
     (call `fit_exercise_history` only if the load is needed), or "descanso".
   - Pending morning supplements (from `diary.supplements`).
   - Today's targets: kcal and protein; one practical tip.

## End of day ("Fechamento do dia")

1. `fit_day` for today.
2. Format:
   - Intake vs target: kcal, protein (and what is missing). If no meals were logged, ask what they ate ("me mande
     foto ou texto das refeições de hoje") instead of giving numbers.
   - If ≥ 30 g of protein is missing and it is not too late, suggest a snack that closes the gap.
   - Supplements still `pending`.
   - Training: done (watch or diary) or not; if they trained without logging sets, ask for them.
   - Steps/water if far below target.
   - Close with one check-in question (energy 1–5 and soreness 0–10) and log the answer later with `fit_log_checkin`.

## Weekly review (Sunday)

1. `fit_report` for the last 7 days and the 7 before; `amaz_period_summary` for the same periods.
2. Format:
   - Training: sessions done vs plan, sets per muscle, PRs.
   - Diet: days logged, average kcal/protein vs target, weight (trend kg/week vs goal), adaptive TDEE if available.
   - Recovery: average sleep, resting HR, HRV, readiness, PAI.
   - 3 wins, 1–2 watch-outs, next week's changes (loads, volume, kcal).
3. Update `plano.md` (week N+1, deload when due) and `fit_settings.targets` if the diet changes, and say what changed.
