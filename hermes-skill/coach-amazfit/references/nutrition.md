# Nutrition: targets, logging and adjustments

## Setting targets (onboarding or goal change)

1. BMR (Mifflin-St Jeor): `fit_day` returns `diary.bmr` once `fit_settings` has sex, birth date and height and a
   weight has been logged.
2. Starting TDEE = BMR × factor:
   - 1.35 sedentary (desk job, < 5k steps, little training)
   - 1.5 trains 3–4×/week or walks 7–9k steps
   - 1.65 trains 5–6×/week and walks a lot
   - 1.8 heavy physical job + training
   Cross-check with the watch: BMR + average `active_kcal` over 14 days (`fit_day`, `amaz_health_metrics daily_goals`).
   Watches usually overestimate; land between the two values.
3. Calories by goal:
   - Fat loss: TDEE − 15 to 25% (≈ 0.5–1% of body weight per week). Negative `goal_rate_kg_per_week`.
   - Recomposition/maintenance: TDEE (±5%).
   - Muscle gain: TDEE + 5 to 10% (≈ 0.25–0.5% of body weight per week).
4. Macros:
   - Protein: 1.6–2.2 g/kg/day (in a deficit 2.0–2.4 g/kg; with obesity use goal weight). Spread over 3–5 meals of 25–50 g.
   - Fat: 0.6–1.0 g/kg (at least ~20% of kcal).
   - Carbs: the rest (more around training).
   - Fibre: ~14 g per 1000 kcal (25–40 g). Water: ~35 ml/kg + 500–1000 ml per hour of training.
5. Save with `fit_settings` `targets` (kcal, protein_g, carbs_g, fat_g, fiber_g, water_ml) and write the reasoning in
   `plano.md` (BMR, factor, deficit/surplus) for later reviews.

## Logging meals

- **Text**: turn it into items with estimated grams and values; one `fit_log_meal` call per meal.
- **Photo**: identify each food, estimate grams using the plate (flat plate ≈ 24–26 cm) and cutlery as scale, add
  cooking oil for fried/sautéed food (1 tablespoon ≈ 115 kcal). `source: "photo"`.
- **Library**: if the food is in `fit_foods` (search first for packaged foods and the user's recipes), use `food` +
  `grams`/`portions`; values are then exact.
- Save to the library: photographed labels, whey/bars/yoghurts the user repeats, home recipes (`basis: "portion"`,
  e.g. "marmita frango batata doce").
- After logging, reply with the meal total (kcal / protein), what is left for the day (`day_remaining`) and, if a lot
  of protein is missing in the evening, one practical suggestion (e.g. plain yoghurt + whey, eggs, tuna).

### Reference values (approximate; Brazilian TACO table / USDA, per 100 g, cooked where relevant)

- White rice, cooked (arroz branco): 128 kcal · P 2.5 · C 28 · F 0.2
- Brown rice, cooked (arroz integral): 124 kcal · P 2.6 · C 26 · F 1.0
- Carioca beans, cooked (feijão carioca): 76 kcal · P 4.8 · C 13.6 · F 0.5
- Pasta, cooked (macarrão): ~158 kcal · P 5.8 · C 31 · F 0.9
- Potato, boiled: 52 kcal · C 12 · Sweet potato, boiled (batata doce): 77 kcal · C 18
- Cassava, boiled (mandioca): 125 kcal · C 30 · Corn couscous (cuscuz): 113 kcal · C 25
- Chicken breast, grilled: 159 kcal · P 32 · F 2.5
- Lean beef (patinho), grilled: ~219 kcal · P 36 · F 7
- Ground beef (acém), sautéed: ~212 kcal · P 27 · F 11
- Tilapia, grilled: ~128 kcal · P 26 · F 2.7 · Canned tuna in water: ~120 kcal · P 26
- Whole egg (1 ≈ 50 g): 73 kcal · P 6.3 · F 4.8
- French roll (pão francês, 1 ≈ 50 g): 150 kcal · P 4 · C 29 · F 1.5
- Tapioca (hydrated starch, 1 disc ≈ 60 g): ~145 kcal · C 35
- Rolled oats (30 g): 118 kcal · P 4.4 · C 20 · F 2.6
- Banana prata (1 medium ≈ 70 g): ~68 kcal · C 18 · Apple (1 medium ≈ 130 g): ~73 kcal · C 20
- Whole milk (200 ml): ~120 kcal · P 6 · C 9 · F 6.6 · Skim milk (200 ml): ~70 kcal · P 6.6
- Plain whole yoghurt (170 g): ~105 kcal · P 7 · F 5
- Mozzarella (1 slice ≈ 20 g): 66 kcal · P 4.5 · F 5 · Requeijão (1 tbsp ≈ 30 g): ~80 kcal
- Olive/vegetable oil (1 tbsp ≈ 13 g): ~115 kcal · Butter (10 g): 73 kcal
- Peanut butter (1 tbsp ≈ 15 g): ~90 kcal · P 4 · F 7
- Whey concentrate (1 scoop ≈ 30 g): ~115–125 kcal · P 20–24 (prefer the label)
- Soft drink (350 ml): ~140 kcal · Beer (350 ml can): ~150 kcal

Household portions: heaped tablespoon of rice ≈ 25 g; rice skimmer spoon (escumadeira) ≈ 90 g; medium ladle of beans
(concha) ≈ 100 g; medium chicken fillet ≈ 120 g; medium steak ≈ 100 g; tablespoon of farofa ≈ 15 g (~60 kcal).

## Weekly adjustments

1. Use `fit_report` over 14–28 days.
2. If `adaptive_tdee.confidence` is `good` or `rough`, it replaces the starting estimate: recompute kcal with the same
   deficit/surplus on top of it.
3. Compare `weight_trend_kg_per_week` with `goal_rate_kg_per_week`. Off by > 0.25 kg/week for 2 weeks → change
   150–250 kcal (carbs/fat, never protein).
4. In a deficit for more than 8–12 weeks with high fatigue and falling sleep/readiness → 1–2 weeks at maintenance.
5. Before cutting calories, check adherence (`days_logged`, `days_kcal_within_10pct`): incomplete logging and weekends
   are often the real problem.

## Meal planning

When asked for a menu: respect preferences/restrictions in `perfil.md`, use simple, affordable Brazilian food, spread
the protein, hit the targets within ±5%, give amounts in grams and household measures, and offer 2–3 swaps per meal.
For training days: a meal with carbs + protein 1–3 h before; afterwards a normal meal with protein is enough.
