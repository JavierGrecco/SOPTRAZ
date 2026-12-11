# SOPTRAZ Field Desktop — aplicación Wails

**Estado:** primer host ejecutable Wails y frontend React + TypeScript en construcción. La primera vista funcional está enfocada en el Centro de seguridad; las demás áreas continúan como módulos siguientes.

## Estructura

- `main.go`: host Wails, ventana, servicios y frontend embebido.
- `internal/bindings.PCCheckBinding`: diagnóstico local del equipo.
- `internal/bindings.SecurityCenterBinding`: postura actual y evidencia histórica.
- `frontend/src`: interfaz React en español, adaptador nativo y estilos responsive.
- `frontend/bindings`: bindings JS/TS generados por Wails en cada compilación; no se versionan.
- `frontend/dist`: salida Vite embebida en el ejecutable; no se versiona.

## Centro de seguridad

La pantalla distingue la política de auditoría actual de los eventos que el sistema conservó. Incluye perfiles de puesto, ventana histórica, cobertura frente al objetivo del perfil, recomendaciones explicadas y advertencias de alcance. Los datos personales del historial permanecen locales. La opción de procesos/4688 está desactivada por defecto y requiere una segunda confirmación explícita; no se captura la línea de comandos.

La interfaz no activa políticas, cambia permisos, ejecuta herramientas externas, repara el equipo, exporta informes ni sincroniza datos. En macOS y Linux los dos informes continúan indicando `unsupported` hasta que se implementen y revisen proveedores nativos.

## Desarrollo local

Requisitos: Go según `go.mod`, Node.js 22.16.0 o compatible con Vite 8 y las dependencias nativas Wails de la plataforma.

Desde `desktop/`:

~~~sh
go run github.com/wailsapp/wails/v3/cmd/wails3 generate bindings -ts -noevents -time-type=Date -d frontend/bindings
cd frontend
npm install
npm run build
cd ..
go run .
~~~

Reconstruir `frontend/dist` antes de iniciar el host Go. El directorio `dist` se embebe en el ejecutable. La generación de bindings se repite después de cambios en las fachadas Go.

## CI

La matriz Desktop instala Node fijado, genera bindings desde los servicios Go, compila TypeScript/Vite y ejecuta `go vet`, `go test` y el detector de carreras en Linux. Las cuatro plataformas deben aprobar antes de considerar validada esta capa.

## Pendiente

- Vistas operativas para diagnóstico PC, mantenimiento, discos, red y toolbox.
- Adaptadores nativos de postura/evidencia en macOS y Linux.
- Validación interactiva en equipos reales, accesibilidad, navegación por teclado y pruebas end-to-end.
- Empaquetado, íconos nativos y firma de instaladores por plataforma.
- Revisión de retención y precedencia GPO/MDM más allá de la primera captura read-only.
