# Registro de decisiones arquitectónicas (ADR)

Las decisiones aceptadas se mantienen aquí. Una ADR registra contexto, alternativas, decisión, consecuencias y estado. No se reemplaza silenciosamente: se crea una ADR que la superseda.

| ID | Decisión | Estado |
|---|---|---|
| ADR-0001 | Monolito modular inicial | Aceptada |
| ADR-0002 | Go + Wails v3 + TypeScript/React | Aceptada para prototipo |
| ADR-0003 | Núcleo canónico por dominio; Python para analítica | Aceptada |
| ADR-0004 | SQLite Field y PostgreSQL Hub | Aceptada como dirección |
| ADR-0005 | IA gratuita primero, failover y modelo local | Aceptada |
| ADR-0006 | Procedimientos tipados y auditables | Aceptada |
| ADR-0007 | Integrar herramientas maduras | Aceptada |
| ADR-0008 | Field y Hub con contratos compartidos | Aceptada |
| ADR-0009 | JSON Schema Draft 2020-12 para contratos | Aceptada |
| ADR-0010 | Ciclo de vida explícito de intervenciones | Aceptada |
| ADR-0011 | Driver SQLite sin CGO para Field | Aceptada para primera implementación |
| ADR-0012 | Registro append-only con hash chain por intervención | Aceptada |
| ADR-0013 | Checkpoints firmados y anclados fuera de Field | Aceptada; implementación parcial |
| ADR-0014 | Agilidad de firma: Ed25519 y ECDSA P-256 | Aceptada para el contrato criptográfico; adaptadores protegidos pendientes |
| ADR-0015 | Catálogo de artefactos TUF con go-tuf/v2 | Primera capa online con targets delegados implementada; root productivo y offline pendientes |
| ADR-0016 | Optimización y mantenimiento modular de Windows | Aceptada como dirección; implementación pendiente |
| ADR-0017 | Almacén durable de confianza TUF en SQLite | Aceptada como decisión de almacenamiento; implementación pendiente |
| ADR-0019 | Verificación offline explícita del catálogo TUF | Aceptada como arquitectura; implementación pendiente |
| ADR-0020 | Fuente de tiempo confiable y recuperación ante relojes incorrectos | Aceptada como política de arquitectura; implementación pendiente |
| ADR-0021 | Diagnóstico read-only del reloj del sistema operativo, separado de evidencia confiable | Aceptada como política; adaptadores pendientes |
| ADR-0022 | Materialización privada de artefactos TUF | Propuesta en PR #109; puertas Windows y revisión independiente pendientes |
| ADR-0023 | Paquetes de herramientas completamente offline para Field | Aceptada como dirección; importación y uso last-known-good pendientes (Issue #121) |
| ADR-0024 | Captura nativa por plataforma y análisis portable con contratos versionados | Criterio arquitectónico adoptado; implementación gradual por capacidad |
| ADR-0025 | Inventario de inicio de aplicaciones empaquetadas Windows | Aceptada como límite de arquitectura; parser de manifiestos parcial; descubrimiento y estado efectivo pendientes |
| ADR-0026 | Postura de auditoría y recomendaciones organizacionales | Aceptada; primera consulta read-only de política Windows en PR #142 |
| ADR-0027 | Evidencia histórica del canal Security de Windows | Implementación inicial read-only en PR #142; validación real e integración pendientes |
| ADR-0028 | Diagnóstico gráfico/GPU multiplataforma de solo lectura | Propuesta; investigación documentada, sin implementación |
| ADR-0029 | Targets TUF no ejecutables para medios de rescate | Propuesta técnica; implementación bloqueada hasta aceptar M1.4 (#5) |
| ADR-0030 | Lectura segura de metadatos del Registro Windows offline | Propuesta; spike Offreg/parser Go, sin lectura de valores implementada |
| ADR-0033 | Autorización explícita del técnico para continuar bajo riesgo | Aceptada; contrato inicial implementado, integración con ejecutores pendiente |
| ADR-0034 | Field Rescue como suite e integración de motores maduros | Aceptada como dirección; selección por release, ejecución y pruebas físicas pendientes |

Documento: [ADR-0033 — Autorización explícita del técnico para continuar bajo riesgo](ADR-0033-technician-risk-override.md).

Pendiente: licencia de distribución, cifrado local, firmas de releases, packaging Python, sincronización e identidad antes de implementar esas funciones.

