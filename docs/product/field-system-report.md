# Informe técnico local de Field

**Estado:** primera utilidad operativa en revisión; diagnóstico estrictamente de solo lectura.  
**Comando:** **soptraz system-report**.  
**Biblioteca integrada:** **github.com/shirou/gopsutil/v4 v4.26.10** (BSD-3-Clause).

## Qué obtiene

El comando reúne en una sola salida:
- sistema operativo y arquitectura; en Linux también distribución, kernel, tiempo encendido y cantidad de procesos;
- modelo/fabricante del procesador y recuento de núcleos físicos/lógicos;
- RAM y memoria virtual total, disponible y usada;
- volúmenes montados, sistema de archivos y espacio libre/usado;
- interfaces de red, estado, MTU y cantidad de direcciones configuradas;
- advertencias por fuente que no respondió o entregó datos incompletos.

Las fuentes que no se pueden consultar quedan como advertencias o campos desconocidos; no se interpretan como un resultado saludable.

## Uso

~~~sh
go run ./cmd/soptraz system-report
go run ./cmd/soptraz system-report --json
go run ./cmd/soptraz system-report --json --include-network-addresses
~~~

Las direcciones IP locales no se incluyen por defecto. La opción **--include-network-addresses** las incorpora deliberadamente. No se recolectan hostname, identificador de host ni direcciones MAC. Los puntos de montaje y nombres de interfaces pueden revelar detalles del entorno; revisar el informe antes de compartirlo.

## Garantías y límites

- Es una instantánea local y de solo lectura: no modifica configuración, discos, servicios ni procesos.
- No ejecuta comandos externos, no inicia conexiones de red y no requiere Internet. En Linux, la información adicional se lee directamente de /etc/os-release y /proc; en macOS y Windows, la versión de kernel permanece sin informar hasta incorporar adaptadores nativos específicos.
- No requiere elevación de privilegios como requisito del comando; algunos datos pueden quedar parciales según permisos y plataforma.
- El tiempo de captura es la hora local observada para contextualizar el informe. No constituye evidencia temporal criptográfica ni se usa para validar el catálogo TUF.
- No es todavía un diagnóstico SMART; tampoco consulta eventos detallados, métricas individuales por proceso, DNS, gateway ni conectividad activa.
- Los porcentajes y la visibilidad de volúmenes dependen de lo que exponga cada sistema operativo y filesystem.

## Siguientes verticales

1. Consolidar primero la salud local del PC con `pc-check`: recursos, procesos, servicios, batería y señales térmicas, todos read-only y sin requerir Internet. La implementación está en revisión en PR #133 y todavía no forma parte de `main`.
2. Añadir eventos/logs, SMART de lectura con smartctl, sensores térmicos completos, ventiladores, drivers e integridad del sistema mediante fuentes reales por plataforma. La presión térmica y las zonas térmicas parciales tienen un informe separado (`thermal-report`) e integración en `pc-check`; la batería también tiene su informe separado. Ninguna de estas fuentes está integrada en `system-report`. SMART depende de cerrar la verificación criptográfica y distribución offline del Tool Pack.
3. Construir un plan de reparación explicable con precondiciones, riesgo, respaldo, rollback y verificación posterior; no habilitar mutaciones hasta cerrar el supervisor seguro.
4. Unificar intervenciones, evidencias, comparación antes/después y exportación de informes.
5. Después de caracterizar el equipo, avanzar a DNS, gateway, rutas y pruebas activas de red únicamente bajo solicitud explícita.
6. Conectar el flujo a la interfaz Field sin duplicar lógica de diagnóstico.


