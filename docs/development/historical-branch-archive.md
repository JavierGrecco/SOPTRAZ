# Archivo de historia de ramas supersedidas

**Fecha:** 2026-11-30  
**PR de archivo:** [#115 — archivar historial de ramas supersedidas](https://github.com/JavierGrecco/SOPTRAZ/pull/115)  
**Base de producto:** `main` en `2498890be61e2f5d9ba2c58296568e57cf0b3c22`.

## Propósito

Reducir referencias de ramas obsoletas sin perder los commits que contienen. El commit de archivo es una integración de **ancestry únicamente**: su árbol de archivos parte del estado actual de `main`, agrega este registro y actualiza la guía de continuidad. Usa las puntas históricas como padres Git adicionales para que sus commits sigan siendo alcanzables desde `main`.

**No se incorpora en bloque ningún archivo de las ramas históricas.** No se restauran versiones antiguas, no se cherry-pickean implementaciones y no se reabre PR #31.

## Puntas históricas preservadas

| Rama histórica | Punta preservada | Exclusivos al corte anterior | Estado / decisión |
|---|---|---:|---|
| `docs/offline-verifier-status` | `faf534d0b0c840442345cdd03c106fdfe12fd988` | 7 commits | Rama documental obsoleta, 42 commits detrás de `main`; sus cambios afectan README, ADR y roadmap y no deben volver a fusionarse en bloque. |
| `fix/tuf-crash-stage-recovery` | `90028e81a6a392d8285f3218ce0854cb9370cfbf` | 185 commits | Rama del PR #31, cerrado como supersedido el 2026-11-29; 88 commits detrás de `main`, 51 archivos históricos. El PR documenta que las capacidades funcionales fueron recuperadas en PRs posteriores (#50, #53, #54, #55, #57, #59, #63, #65, #66, #68, #70, #71/#72/#75/#76/#79/#82/#84, #91/#94/#98). La investigación y evidencia útiles se reescribieron en PR #102. |

## Qué cambia y qué no

- Se conserva la alcanzabilidad de las dos puntas anteriores desde el historial Git de `main`.
- El árbol de producto no recibe el código ni la documentación antigua de esas ramas.
- No cambia el código TUF, el materializador, el supervisor ni la política de ejecución.
- PR #109 sigue siendo la única rama activa de desarrollo de producto y permanece en draft.
- **Limpieza comprobada:** Branch hygiene #84 (run `46353885856`) aprobó 14/14 pruebas y dejó `deleted=3, skipped=2`. Eliminó `docs/offline-verifier-status` y `fix/tuf-crash-stage-recovery` porque sus puntas ya no tenían commits exclusivos respecto de `main`; eliminó `maintenance/archive-historical-branch-ancestry` al comprobar el SHA exacto de PR #115. Conservó `main` y `feat/private-artifact-materializer`.

## Resultado estable esperado

Una vez que Branch hygiene confirme la limpieza, el inventario de ramas debe quedar reducido a:

1. `main`
2. `feat/private-artifact-materializer` (PR #109, draft)

Los commits históricos seguirán siendo ancestros de `main`; los nombres de rama obsoletos dejarán de aparecer en el inventario.
