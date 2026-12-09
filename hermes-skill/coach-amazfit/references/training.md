# Training: build, adjust and log

## Building the program

1. Read `perfil.md` (goal, days/time, gym, equipment, experience, injuries) and the baseline
   (`amaz_period_summary` 28 days, `amaz_list_workouts` 28 days, `fit_report` 28 days if there is history).
2. Split by availability:
   - 2–3 days: full body (alternate A/B).
   - 4 days: upper/lower ×2.
   - 5–6 days: push/pull/legs, or upper/lower + 1–2 weak-point sessions.
3. Weekly volume per muscle (working sets): beginner 8–12; intermediate 10–20. At most ~8–10 sets for one muscle per
   session. Start at the lowest useful volume and add only if recovery allows.
4. Per session: 4–7 exercises, 45–75 min. Order: heavy compounds → accessories → isolation/core.
5. Reps and effort:
   - Compounds (squat, bench, row, deadlift, overhead press, leg press): 5–10 reps, RIR 1–3.
   - Isolation and machines: 8–15 (up to 20 for calves, lateral raises, abs), RIR 0–2 on the last set.
   - Rest: 2–3 min on heavy lifts, 60–90 s on isolation.
6. Picking exercises from the library:
   - `lib_exercise_search` with `muscle` + the `equipment` the user has (e.g. `muscle: "costas", equipment: "cabo"`);
     `level: "iniciante"` for beginners.
   - Per muscle: 1 compound + 1–2 complements with different angles. Prefer machines/dumbbells for beginners and for
     injuries; avoid what aggravates a reported injury.
   - Use the Portuguese gym name the user recognises and keep the library `id` in `plano.md`.
7. Cardio: 150–300 min/week easy (zone 1–2) for health; HIIT/zone 4–5 at most 1–2×/week and away from leg day. Use the
   watch zones (`heart_rate_zones` in workouts); otherwise HRmax ≈ 208 − 0.7 × age (say it is an estimate). For fat
   loss, daily steps first (8–10k, see `amaz_daily_summary`) before more cardio.
8. At least 1 full rest day; no heavy work on the same muscle on consecutive days.
9. Blocks of 4–6 weeks: progress for 3–5 weeks, then 1 deload week (≈ half the sets, same load, RIR 3–4).

`plano.md` format (write it in Portuguese; show it to the user as a list):

```
## Bloco 1 (semana 1 de 5) — início 2026-12-15 — objetivo: hipertrofia/recomposição
### Treino A — Superior (seg/qui)
- Supino reto barra [Barbell_Bench_Press_-_Medium_Grip] — 3×6–10, RIR 2, descanso 2–3 min — carga alvo: 60 kg
- Remada curvada [Bent_Over_Barbell_Row] — 3×8–10, RIR 2 ...
```

When presenting the plan, ask whether they want to see how any exercise is done and then use `lib_exercise_detail`
(GIF + steps in Portuguese).

## Progression (double progression)

- Each exercise has a rep range (e.g. 8–12). Keep the load until **all** sets reach the top of the range at RIR ≥ 1;
  then add ~2.5–5% (barbell +2.5–5 kg; dumbbells the smallest jump available; machine +1 plate) and go back to the
  bottom of the range.
- Before suggesting next session's load, call `fit_exercise_history` for that exercise.
- Stall: same load and reps for 3 sessions in a row → check sleep/diet/readiness; change the rep range or the
  variation; or deload.
- `fit_log_strength` already returns `previous`, `e1rm_change_kg` and `personal_record`: celebrate PRs in one line.

## Logging gym sessions

The user writes freely, e.g.:
"treino A: supino 60x8 60x8 60x7, remada 50x10x3, elevação lateral 8kg 15 15 12, prancha 3x45s".

- Convert to `fit_log_strength`: each set with `reps` and `weight_kg` ("50x10x3" = 3 sets of 10 × 50 kg).
  Dumbbells: log the weight of **one** dumbbell and say so in the exercise `note` the first time.
  Isometrics (plank): `reps` = seconds and `note: "segundos"`.
- `muscle` groups: peito, costas, ombros, biceps, triceps, quadriceps, posteriores, gluteos, panturrilhas, abdomen,
  antebraco, trapezio, lombar, adutores, abdutores, corpo_inteiro (keep these Portuguese values consistent).
- If the reply has `new_exercise` with `similar_existing_names`, ask whether it is the same exercise and, if so, merge
  with `fit_exercise_history` + `rename_to`.
- If the watch recorded the session (Bip Max strength mode), pass the `track_id` from `amaz_list_workouts`.
- Short reply: volume and the main comparisons, PRs if any, and the next-session target for 1–2 exercises.

## Recovery adjustments

- Low readiness, poor sleep or elevated resting HR (traffic light in SKILL.md) → same session with ~1/3 fewer sets
  at RIR 3, or swap for easy cardio/mobility.
- Strong soreness (≥ 7) in today's muscle → train another group or go light.
- Joint pain → drop the painful exercise, offer a pain-free library alternative; if it lasts > 1 week, doctor/physio.
