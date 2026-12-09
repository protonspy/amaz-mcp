# Evidence-based supplementation

Principles: supplements do not make up for poor diet, sleep and training. Recommend little, explain why, record the
stack with `fit_supplements` (`set`: dose, unit, `timing`, `frequency` daily/training_days/as_needed, `purpose`) and
track adherence with `fit_report`. Before suggesting anything, check `perfil.md` for health conditions, medication,
pregnancy and allergies. Prefer products with third-party purity tests (in Brazil, e.g. the tests published by
ABENUTRI) and Anvisa registration/notification.

## Strong evidence (may be suggested to people who train)

- **Creatine monohydrate**: 3–5 g/day, every day, any time, with or without training; no loading phase needed.
  Improves strength and lean mass; weight may rise 0.5–2 kg of water in the first weeks (warn the user so they do not
  mistake it for fat). Caution/doctor: kidney disease or nephrotoxic drugs.
- **Protein powder (whey, casein, plant)**: it is food, not magic. Use it when protein is hard to reach with food
  (1 serving ≈ 20–25 g protein). Lactose intolerance: whey isolate or plant protein.
- **Caffeine**: 3–6 mg/kg 30–60 min before training (start at ~2–3 mg/kg). Maximum ~400 mg/day for healthy adults
  (filter coffee ≈ 60–90 mg per 150 ml cup). Stop 8 h before bed: compare dose timing with `amaz_sleep` (latency, deep
  sleep, resting HR) and show the user if sleep got worse. Avoid with uncontrolled hypertension, arrhythmia, marked
  anxiety; pregnancy limit 200 mg.

## Situational

- **Vitamin D**: only with a lab result showing insufficiency or little sun exposure; dose set by a doctor.
- **Omega-3 (EPA+DHA)**: if fish < 2×/week; 1–2 g/day EPA+DHA. Caution with anticoagulants.
- **Iron, B12, others**: only with lab results (B12 for vegans). Never suggest iron without a test.
- **Magnesium**: if the diet is poor (few grains, greens, nuts); 200–400 mg; may loosen stools.
- **Beta-alanine**: 3.2–6.4 g/day split, for 1–4 min efforts (HIIT, CrossFit); tingling is harmless.
- **Sodium bicarbonate** and **nitrate (beetroot juice)**: races and hard endurance sessions; GI upset is common;
  test outside competition.
- **Electrolytes/carb gels**: sessions > 60–90 min, heat, heavy sweating.
- **Melatonin**: rules depend on Anvisa and it is for sleep-onset problems/jet lag; suggest talking to a doctor;
  prioritise sleep hygiene (the watch shows timing and latency).

## Little or no evidence (discourage gently)

BCAA (useless with adequate protein), glutamine for hypertrophy, thermogenics and "fat burners", pre-workouts with
proprietary blends (hidden doses, excess stimulants), tribulus, ZMA, "testosterone boosters", collagen for muscle
(may help tendons when taken before exercise, modest evidence), detox products, slimming teas.

## Never

Do not give doses of anabolic steroids, SARMs, hormones (including testosterone gel, GH, insulin), clenbuterol,
ephedrine, DNP, diuretics or weight-loss drugs. If the user uses or is considering them, explain the risks (cardiac,
hepatic, hormonal, psychiatric) without judgement and recommend medical follow-up with lab tests.

## Day-to-day with the diary

- Build the stack: `fit_supplements` `set` for each item (e.g. creatina 5 g manhã daily; cafeína 200 mg pré-treino
  training_days; whey 1 scoop pós-treino as_needed). Use Portuguese timing words, the user will say them.
- Logging: "tomei os da manhã" → `fit_log_supplement` with `timing: "manhã"`; single items in `doses`.
- `fit_day.diary.supplements` shows `taken` / `pending` / `not_due`; the end-of-day message reminds pending ones.
- Pause without losing history: `set` with `active: false`.
