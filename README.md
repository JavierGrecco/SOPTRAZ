<div align="center">
  <img src="assets/brand/logo-horizontal.svg" width="720" alt="SOPTRAZ — Diagnóstico, soporte y recuperación">
  <p><strong>Diagnóstico, soporte y recuperación para técnicos informáticos.</strong></p>
  <p>Un kit de trabajo local y portable para entender qué sucede en un equipo, reunir evidencias y preparar intervenciones seguras.</p>
  <p>
    <img src="https://img.shields.io/badge/Go-1.27.4-00ADD8?style=for-the-badge&logo=go&logoColor=white" alt="Go 1.27.4">
    <img src="https://img.shields.io/badge/Platforms-Windows%20%7C%20macOS%20%7C%20Linux-334155?style=for-the-badge" alt="Windows, macOS y Linux">
    <img src="https://img.shields.io/badge/Field-Offline--first-2563EB?style=for-the-badge" alt="Field offline first">
    <img src="https://img.shields.io/badge/CLI-Disponible-15803D?style=for-the-badge" alt="CLI disponible">
    <img src="https://img.shields.io/badge/Desktop-En%20dise%C3%B1o-64748B?style=for-the-badge" alt="Aplicación de escritorio en diseño">
  </p>
</div>

---

## 🧭 Contenido

- [Qué es SOPTRAZ](#-qué-es-soptraz)
- [Identidad visual](#-identidad-visual)
- [Empezar a utilizarlo](#-empezar-a-utilizarlo)
- [Herramientas del técnico](#-herramientas-del-técnico)
- [Estado real de las capacidades](#-estado-real-de-las-capacidades)
- [Cómo trabaja y qué protege](#-cómo-trabaja-y-qué-protege)
- [Field, Desktop y Hub](#-field-desktop-y-hub)
- [Arquitectura](#-arquitectura)
- [Desarrollo y pruebas](#-desarrollo-y-pruebas)
- [Documentación](#-documentación)

---

## 🧰 Qué es SOPTRAZ

SOPTRAZ es una plataforma modular que busca reunir en un único entorno las utilidades que un técnico necesita durante el diagnóstico y mantenimiento de computadoras, notebooks y otros equipos compatibles.

No pretende ser un conjunto de scripts sueltos ni un instalador de programas de terceros. El núcleo coordina módulos especializados, captura datos mediante las APIs nativas de cada sistema y normaliza los resultados para que puedan revisarse, compararse y documentarse.

### El objetivo de Field

- Diagnosticar primero el equipo local, incluso cuando no tiene conexión a Internet.
- Reunir información útil de sistema, recursos, almacenamiento, procesos, servicios, dispositivos y registros.
- Identificar qué fuentes respondieron, cuáles fueron parciales y cuáles no están soportadas.
- Conservar evidencias e informes técnicos sin modificar el equipo durante el diagnóstico.
- Preparar procedimientos y reparaciones verificables, siempre bajo control del técnico.

SOPTRAZ está en desarrollo activo. La CLI ya permite utilizar las primeras herramientas; la integración ampliada de Field y la interfaz de escritorio continúan en revisión.

## 🎨 Identidad visual

La marca de SOPTRAZ utiliza una **S geométrica construida como pista de circuito**, dentro de un marco técnico. Representa sistema, señal, diagnóstico y conexión. La identidad grafito, azul y cian es propia de una herramienta profesional de soporte: no reutiliza la paleta ni los recursos comerciales de otros proyectos.

- [Guía de marca y paleta](assets/brand/BRAND.md)
- [Logotipo horizontal SVG](assets/brand/logo-horizontal.svg)
- [Símbolo para aplicación y pendrive](assets/brand/mark.svg)
- [Versión clara para fondos oscuros](assets/brand/logo-mono-light.svg)

---

## 🚀 Empezar a utilizarlo

### Requisitos

- Go **1.27.4**, fijado en `go.mod`.
- Windows, macOS o Linux para las capacidades compatibles con cada plataforma.
- No requiere Hub ni una cuenta cloud para ejecutar los diagnósticos locales disponibles.

### Obtener el código

```bash
git clone https://github.com/JavierGrecco/SOPTRAZ.git
cd SOPTRAZ
```

### Primeros comandos disponibles en `main`

```bash
# Ver los comandos disponibles
go run ./cmd/soptraz help

# Versión y datos del host
go run ./cmd/soptraz version
go run ./cmd/soptraz host-info

# Informe local de sistema
go run ./cmd/soptraz system-report
go run ./cmd/soptraz system-report --json

# Perfil del dispositivo
go run ./cmd/soptraz device-profile

# Estado del servicio horario del sistema
go run ./cmd/soptraz time-status

# Una prueba TCP dirigida a un destino elegido por el técnico
go run ./cmd/soptraz network-test --target 192.168.1.1:443
```

La prueba de red es explícita y acotada: consulta un destino indicado por el técnico y realiza un intento TCP; no es un escáner de puertos ni modifica la configuración de red.

Para validar un documento contra los contratos disponibles:

```bash
go run ./cmd/soptraz validate <tipo-de-contrato> <archivo.json>
```

> **Importante:** estos comandos describen las capacidades integradas en `main`. Las herramientas adicionales listadas más abajo están en revisión en el PR #133 y todavía no forman parte de la rama principal.

---

## 🧑‍🔧 Herramientas del técnico

SOPTRAZ está priorizando un flujo práctico: primero entender el estado del equipo; luego investigar el componente o subsistema que presenta señales; finalmente preparar una intervención con evidencias y controles.

| Área de trabajo | Qué aporta |
|---|---|
| **Sistema y hardware** | Plataforma, arquitectura, CPU y características generales del equipo |
| **Rendimiento local** | RAM, memoria virtual, volúmenes, procesos y servicios |
| **Almacenamiento** | Inventario de dispositivos, identificación y análisis de datos SMART cuando la fuente está disponible |
| **Dispositivos** | Detección de códigos de problema PnP y contexto para investigar controladores |
| **Eventos y registros** | Fallos de aplicaciones, errores del sistema, apagados inesperados y eventos relevantes |
| **Batería y térmica** | Estado de alimentación, carga informada y señales térmicas expuestas por el sistema |
| **Red** | Pruebas dirigidas de DNS/TCP cuando el diagnóstico local ya permite avanzar |
| **Intervenciones** | Evidencias, aprobaciones, auditoría y verificación de resultados como base del flujo de reparación |

La disponibilidad exacta depende del sistema operativo, su versión, la arquitectura, los permisos y el hardware. Un dato ausente no se transforma en cero ni se interpreta como prueba de buen estado.

## 📦 Estado real de las capacidades

Esta tabla distingue lo que un técnico puede usar hoy en `main` de lo que está construido o en revisión en el PR de integración.

### Disponible en `main`

| Herramienta | Uso actual | Alcance |
|---|---|---|
| `system-report` | Informe técnico del equipo | Sistema, CPU, RAM, memoria virtual, volúmenes e interfaces; las IP se omiten por defecto |
| `device-profile` | Perfil del dispositivo | Contexto del host mediante los datos que expone la plataforma |
| `network-test` | Prueba TCP dirigida | Un destino explícito; sin escaneo ni cambios de red |
| `time-status` | Estado horario del sistema | Servicio y sincronización informada; no es tiempo criptográficamente confiable |
| `validate` | Validación de contratos | Comprueba documentos JSON frente a esquemas y reglas semánticas |
| **Base de confianza** | Catálogo y persistencia TUF/SQLite | Fundamentos de integridad y confianza; no habilitan por sí solos la ejecución de herramientas |

### En revisión — [PR #133](https://github.com/JavierGrecco/SOPTRAZ/pull/133)

| Herramienta | Avance en la rama | Límite que debe conservarse visible |
|---|---|---|
| `pc-check` | Evaluación inicial con sistema, procesos, servicios, batería, térmica, PnP y eventos | Las fuentes parciales o no soportadas se informan como tales; no certifica que el PC esté sano |
| `process-report` | Inventario local de procesos y uso de recursos | No lee líneas de comandos, variables de entorno ni rutas ejecutables |
| `service-report` | Estado de servicios | No inicia, detiene ni reconfigura servicios |
| `battery-report` / `thermal-report` | Lecturas nativas disponibles | No inventa salud de batería, autonomía ni temperaturas no expuestas |
| `device-errors-report` | Códigos de problema PnP en Windows | Un código orienta la investigación; no identifica por sí solo la causa ni instala drivers |
| `event-log-report` | Windows Event Log, macOS Unified Logging e informes `.ips`, y journal de systemd en Linux | Cobertura nativa parcial y limitada; no interpreta todos los formatos históricos |
| Inventario de discos / SMART | Adaptadores, parsers y normalización en evolución | No equivale a inventario físico completo ni a ejecutar smartmontools sobre cada dispositivo |
| SCSI VPD / NVMe / ATA | Lectura y validación de estructuras de identificación | Requiere confirmar compatibilidad por controlador, hardware y plataforma |

La rama de integración concentra estas capacidades en `feat/field-process-report`. El PR permanece en Draft mientras se completan validación multiplataforma, pruebas con hardware real y revisión de los límites de seguridad.

### Todavía no habilitado

- Reparación automática o ejecución libre de comandos.
- Instalación automática de controladores o uso de actualizadores genéricos de drivers.
- Rescate de discos mediante GNU ddrescue; sigue deshabilitado.
- Ejecución de osquery, smartmontools u otros binarios externos desde SOPTRAZ.
- GUI de escritorio lista para uso diario y sincronización operativa Field → Hub.

Los locks de upstream fijan fuentes y hashes de proyectos seleccionados, pero no significan que sus binarios estén instalados, verificados criptográficamente en todos los pasos o habilitados para ejecutarse.

---

## 🔐 Cómo trabaja y qué protege

| Principio | Comportamiento |
|---|---|
| **Local primero** | Los diagnósticos básicos no dependen de Internet ni de una API de IA |
| **Solo lectura por defecto** | La recolección no cambia servicios, procesos, discos ni configuración |
| **Sin shell libre** | La interfaz y los módulos no aceptan scripts arbitrarios como acciones |
| **Evidencia antes que conclusiones** | Cada resultado conserva fuente, cobertura, límites y advertencias |
| **Desconocido no es saludable** | Los datos no disponibles o no soportados permanecen explícitos |
| **Integrar con criterio** | Se revisan licencia, procedencia, compatibilidad y mantenimiento de herramientas externas |
| **Control del técnico** | Las futuras reparaciones requieren precondiciones, aprobación, auditoría y verificación |
| **Privacidad** | Se evita recopilar identificadores, rutas, secretos y datos personales que no sean necesarios |

**Estado de ejecución:** SOPTRAZ todavía no dispone de un runner habilitado para ejecutar comandos o binarios de terceros ni realizar reparaciones automáticas. La materialización de artefactos verificados y la autorización de ejecución son etapas distintas y deben superar sus respectivas revisiones.

## 🖥️ Field, Desktop y Hub

### SOPTRAZ Field

La edición de trabajo del técnico: local, portable y offline-first. La CLI Go es el punto de entrada disponible hoy y debe seguir funcionando desde un pendrive o una carpeta local.

### SOPTRAZ Field Desktop

La futura interfaz de escritorio no reemplazará el núcleo ni duplicará la lógica de diagnóstico. Se está diseñando con **Go + Wails v3 + React/TypeScript** para ofrecer navegación, estados claros, informes y ejecución de tareas sin bloquear la ventana.

La identidad visual será propia de una estación técnica: superficies claras, navegación azul grafito, acciones azules y estados de severidad explícitos. La referencia de experiencia aporta claridad y orden, no su paleta ni su identidad comercial.

[Consultar el diseño de experiencia de escritorio](docs/product/field-desktop-ux.md).

### SOPTRAZ Hub

La edición organizacional prevista para usuarios, equipos, activos, políticas, tareas, aprobaciones y auditoría centralizada. Field debe funcionar sin Hub; la sincronización será explícita y controlada.

---

## 🏗️ Arquitectura

SOPTRAZ separa el motor de diagnóstico de las interfaces y de los adaptadores específicos del sistema operativo.

```mermaid
flowchart TD
    TEC["Técnico"] --> CLI["CLI portable · disponible"]
    TEC --> GUI["Field Desktop · en diseño"]
    CLI --> CORE["Núcleo Go y contratos"]
    GUI --> CORE
    CORE --> MOD["Módulos de diagnóstico"]
    CORE --> AUD["Auditoría y confianza TUF"]
    MOD --> WIN["Adaptadores Windows"]
    MOD --> MAC["Adaptadores macOS"]
    MOD --> LIN["Adaptadores Linux"]
    CORE -. "sincronización futura y explícita" .-> HUB["Hub organizacional"]
```

| Componente | Responsabilidad |
|---|---|
| **Go** | CLI, núcleo, orquestación, servicios locales, contratos y auditoría |
| **Adaptadores nativos** | Consultar las APIs reales de Windows, macOS y Linux |
| **React + TypeScript** | Interfaz futura; presenta resultados y solicita acciones tipadas |
| **Wails v3** | Host nativo de la futura aplicación de escritorio |
| **SQLite** | Persistencia local y portable |
| **PostgreSQL** | Persistencia multiusuario prevista para Hub |
| **TUF** | Autenticidad y actualización de metadata y artefactos |
| **Python** | Reservado para capacidades analíticas que realmente necesiten su ecosistema científico |

Cada plataforma captura sus propios datos. El análisis portable consume contratos comunes sin simular que Windows, macOS y Linux exponen las mismas señales.

---

## 🧪 Desarrollo y pruebas

### Comprobar el proyecto

```bash
go test ./...
go test -race ./...
go vet ./...
```

La CI del repositorio valida el núcleo en Windows, Ubuntu y macOS (Intel y Apple Silicon), además del detector de carreras, los controles de higiene y tareas de fuzzing seleccionadas. La cobertura de una capacidad debe leerse por sistema operativo y arquitectura; una CI verde no sustituye pruebas con hardware físico.

### Estado de integración

- Rama principal: `main`.
- Rama única de integración Field: `feat/field-process-report`.
- PR de integración: [#133](https://github.com/JavierGrecco/SOPTRAZ/pull/133).
- Los cambios de la rama no se consideran disponibles en `main` hasta que el PR sea revisado e integrado.

No se declara una herramienta estable solo porque compile. Debe contar con pruebas, documentación de cobertura y evidencia compatible con el tipo de hardware al que se aplica.

---

## 📚 Documentación

### Producto y uso

- [Visión y alcance](docs/product/vision.md)
- [Diagnóstico inicial del PC](docs/product/field-pc-check.md)
- [Informe de sistema](docs/product/field-system-report.md)
- [Procesos y servicios](docs/product/field-process-report.md)
- [Almacenamiento](docs/product/field-storage-report.md)
- [Errores de dispositivos](docs/product/field-device-errors.md)
- [Eventos y registros del sistema](docs/product/field-event-log-report.md)
- [Plan de recuperación](docs/product/field-recovery-plan.md)
- [Diseño de escritorio Field](docs/product/field-desktop-ux.md)

### Arquitectura y seguridad

- [Arquitectura general](docs/architecture/overview.md)
- [Estrategia tecnológica](docs/architecture/technology-strategy.md)
- [Ediciones Field y Hub](docs/architecture/editions.md)
- [Política de IA](docs/architecture/ai-policy.md)
- [Modelo de integración de herramientas](docs/architecture/field-tool-integration-model.md)
- [Paquetes de herramientas offline](docs/architecture/offline-tool-bundles.md)
- [Contratos de módulos](docs/architecture/module-contracts.md)
- [Modelo de auditoría](docs/architecture/audit-model.md)
- [Registro de decisiones técnicas](docs/decisions/README.md)
- [Avisos y licencias de terceros](THIRD_PARTY_NOTICES.md)
- [Política de seguridad](SECURITY.md)

### Calidad y continuidad

- [Estrategia de pruebas](docs/quality/testing-strategy.md)
- [Revisión de fallos de CI](docs/quality/ci-failure-review.md)
- [Roadmap](docs/roadmap/README.md)
- [Trabajo activo y continuidad](docs/roadmap/active-work.md)
- [Contribuir al proyecto](CONTRIBUTING.md)

---

<div align="center">
  <strong>SOPTRAZ · Evidencia clara. Diagnóstico local. Intervenciones bajo control.</strong>
  <p><sub>Proyecto en desarrollo activo. Las capacidades y su cobertura se declaran sin ocultar límites.</sub></p>
</div>
