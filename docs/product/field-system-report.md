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

1. Añadir red de diagnóstico pasivo y pruebas activas únicamente bajo solicitud explícita (DNS, gateway y TCP a destino elegido).
2. Incorporar salud de almacenamiento: SMART de lectura con smartctl, una vez que el paquete offline, procedencia y política last-known-good estén aceptados.
3. Agregar eventos/logs y servicios por sistema operativo, manteniendo límites de recolección y redacción.
4. Unificar intervenciones, evidencia y exportación de informes.
5. Conectar el flujo a la interfaz Field sin duplicar lógica de diagnóstico.

La biblioteca gopsutil se usa como adaptador multiplataforma para señales locales. Su licencia y avisos están en THIRD_PARTY_NOTICES.md.
