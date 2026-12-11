# SOPTRAZ Field Desktop — módulo de integración

**Estado:** adaptadores de servicios Wails en revisión. Todavía no es una aplicación de escritorio ejecutable ni incluye la interfaz visual final.

## Objetivo

Este módulo aísla Wails v3 del módulo raíz para que el CLI portable no herede dependencias de WebView, GTK, WebKit ni tooling gráfico. La versión de Wails está fijada en `go.mod` a **v3.1.0**.

## Qué contiene hoy

- `internal/bindings.PCCheckBinding`: fachada estrecha para el diagnóstico local read-only del equipo.
- `internal/bindings.SecurityCenterBinding`: fachada para consultar la postura de auditoría actual y la evidencia histórica retenida, sin mezclarlas.
- Servicios de aplicación asíncronos para ambos informes: iniciar, consultar y cancelar; contexto ligado al ciclo de vida de Wails e historial en memoria acotado.
- La consulta del Centro de seguridad utiliza los proveedores nativos compartidos del núcleo. En Windows lee el canal Security y la política de auditoría del sistema; macOS/Linux conservan el estado `unsupported` hasta implementar adaptadores nativos revisados.
- La captura de creación de procesos (evento 4688) está desactivada por defecto y requiere una confirmación explícita adicional. No se captura línea de comandos ni se conserva XML original.
- Las respuestas son DTO tipados y acotados. No se expone shell, XML crudo, ejecución de herramientas, reparación, modificación de políticas, exportación ni sincronización remota. La evidencia histórica puede contener identidades, direcciones IP y rutas de ejecutables; por eso permanece local y en memoria.

El diagnóstico PC y los dos informes de seguridad reutilizan los casos de uso y módulos del núcleo; no se duplica la lógica en esta capa.

## Validación

Desde este directorio:

```sh
go mod download
go mod verify
go vet ./...
go test -count=1 ./...
go test -race -count=1 ./...
```

La CI de este módulo compila, analiza y prueba los adaptadores en Windows, Linux, macOS Apple Silicon y macOS Intel; en Linux también ejecuta el detector de carreras. La generación de bindings Wails se habilitará cuando exista el entrypoint del host de escritorio. En esta etapa no hay una aplicación ejecutable ni bindings de frontend generados.

## Lo que sigue pendiente

- Entry point nativo y ciclo de vida de la aplicación.
- Frontend React + TypeScript y diseño visual final, con vistas separadas para «Postura actual» y «Evidencia histórica».
- Consentimiento visual y revisión de privacidad antes de habilitar eventos de creación de procesos.
- Generación y revisión de bindings consumidos por la interfaz.
- Evaluación de retención, permisos y políticas GPO/MDM más allá de la primera captura read-only.
- Pruebas interactivas en hardware real y empaquetado firmado por plataforma.
