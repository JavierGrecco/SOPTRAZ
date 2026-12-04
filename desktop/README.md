# SOPTRAZ Field Desktop — módulo de integración

**Estado:** adaptador de servicio Wails en revisión. Todavía no es una aplicación de escritorio ejecutable ni incluye la interfaz visual final.

## Objetivo

Este módulo aísla Wails v3 del módulo raíz para que el CLI portable no herede dependencias de WebView, GTK, WebKit ni tooling gráfico. La versión de Wails está fijada en `go.mod` a **v3.1.0**.

## Qué contiene hoy

- `internal/bindings.PCCheckBinding`: fachada estrecha para el futuro frontend.
- Hooks de inicio y cierre de Wails que conectan el contexto de aplicación con el servicio compartido.
- Solo tres métodos destinados a la UI: iniciar, consultar y cancelar un diagnóstico PC.
- Pruebas del contrato y de cancelación del ciclo de vida.

El diagnóstico lo implementa `internal/usecases/pccheck` del núcleo; no se duplica en esta capa. No se habilitan shell, herramientas externas, reparación, escritura ni pruebas activas de red.

## Validación

Desde este directorio:

```sh
go mod download
go mod verify
go vet ./...
go test -count=1 ./...
go test -race -count=1 ./...
```

La CI de este módulo compila, analiza y prueba el adaptador en Windows, Linux, macOS Apple Silicon y macOS Intel; en Linux también ejecuta el detector de carreras. La generación de bindings Wails se habilitará cuando exista el entrypoint del host de escritorio. En esta etapa no hay una aplicación ejecutable ni bindings de frontend generados.

## Lo que sigue pendiente

- Entry point nativo y ciclo de vida de la aplicación.
- Frontend React + TypeScript y diseño visual final.
- Generación y revisión de bindings consumidos por la interfaz.
- Pruebas interactivas en hardware real y empaquetado firmado por plataforma.
