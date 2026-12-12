# Informe de recomendaciones de optimización Windows

**Comandos CLI en PR #142:** `soptraz windows-optimization-report [--json]` y `soptraz windows-startup-report [--json]`  
**Desktop:** panel Mantenimiento Windows conectado al mismo núcleo Go (PR #142; todavía no integrado en `main`).  
**Estado:** motor y pantalla de consulta de solo lectura; no cambia servicios, aplicaciones ni tareas.  
**Objetivo:** ofrecer recomendaciones según la versión/build, la edición y la configuración real del equipo, sin presets ciegos ni promesas universales de rendimiento.

## Qué detecta esta primera versión

- Build, edición y arquitectura de Windows desde el registro local.
- Solo reconoce builds base revisados:
  - Windows 10 21H2 / LTSC 2021: 19044.
  - Windows 10 22H2: 19045.
  - Windows 11 21H2: 22000.
  - Windows 11 22H2: 22621.
  - Windows 11 23H2: 22631.
  - Windows 11 24H2: 26100.
  - Windows 11 25H2: 26200.
  - Windows 11 26H1: 28000.
  - Windows 11 26H2: 26300.
- Usa el build exacto como identificador primario de versión. Builds preview, builds nuevos y números no incluidos quedan `unsupported_build` y no reciben reglas hasta que se revisen.
- Lee el estado visible de SCM, el tipo de inicio (automático, automático retrasado, manual, deshabilitado) y la configuración de trigger-start cuando Windows permite consultarla.
- Consulta las dependencias directas declaradas de cada servicio y cuántos servicios dependen de él, incluyendo dependientes detenidos.
- Limita la inspección de configuración a nueve servicios con función, consecuencias y regla de revisión declaradas.
- Distingue presencia `present`, `not_present` y `unknown`. Si no se puede consultar la configuración, la salida es evidencia insuficiente y no se recomienda cambiar ese servicio.

La lectura utiliza APIs locales de Windows y permisos de consulta. La consulta de configuración respeta el máximo documentado de 8 KiB por buffer. Para la topología consulta `QueryServiceConfigW` y `EnumDependentServices` con `SERVICE_STATE_ALL`. No lee nombres de los servicios dependientes; solo su cantidad. Si la lista de dependencias declaradas o el recuento de dependientes no puede consultarse por completo, el dato queda desconocido y se bloquea la revisión condicional de cambios. No solicita permisos para cambiar, iniciar o detener servicios. No inicia, detiene, deshabilita ni reconfigura servicios; no termina procesos; no escribe en el registro; no cambia tareas, aplicaciones, funciones ni políticas.

## Cómo interpretar el rendimiento

No hay porcentajes generales fiables que puedan prometerse por apagar un servicio. Un servicio detenido o configurado como manual/por activación normalmente no consume CPU de forma continua. En esos casos, deshabilitarlo puede no ahorrar nada.

Microsoft recomienda utilizar trigger-start para servicios que solo se necesitan ante determinados eventos. SOPTRAZ muestra esa configuración y evita reemplazarla por una desactivación fija. Para Windows Search, el primer ajuste es reducir las ubicaciones y extensiones indexadas y medir SearchIndexer; apagar WSearch puede degradar la búsqueda y no es una recomendación general de rendimiento.

SOPTRAZ solo podrá atribuir un beneficio a una acción cuando exista una hipótesis medible y comparación antes/después en el mismo equipo y condiciones. La memoria liberada en una captura, un proceso con uso elevado en un instante o el hecho de que un servicio figure como `running` no demuestran por sí solos una mejora posible.

## Catálogo inicial

| Servicio | Qué hace | Recomendación | Beneficio posible | Consecuencia de deshabilitarlo |
|---|---|---|---|---|
| `WSearch` | Indexa nombres/contenido de archivos, correo y otros elementos para búsquedas rápidas. | Conservar. Ajustar ubicaciones y tipos indexados primero. Revisar solo si hay uso sostenido atribuible a SearchIndexer. | Menor CPU/I/O solo si la indexación demostrada es el cuello de botella; sin porcentaje universal. | Búsquedas Start/Explorer/Outlook más lentas o incompletas; reconstruir el índice puede tardar. |
| `SysMain` | Aprende patrones de uso y prepara datos para mejorar apertura de aplicaciones. | No apagar por tener SSD. Considerar prueba A/B solo si HDD/latencia y trazas señalan al servicio. | Podría reducir contención en un caso concreto; puede empeorar la apertura de aplicaciones. | Menor precarga y tiempos de inicio/apertura potencialmente peores. |
| `Spooler` | Administra impresoras y colas de impresión, incluida impresión PDF. | Conservar. Revisar inicio manual solo en equipos sin impresoras, PDF ni dependencias. | Normalmente insignificante. | Se rompe impresión local/red y flujos que dependan del servicio. |
| `Fax` | Compatibilidad con módem/servidor de fax. | Mantener bajo demanda; revisar solo si se confirma que no se usa y está en automático. | Por lo general nulo, especialmente si ya es manual. | Aplicaciones de fax dejan de funcionar. |
| `MapsBroker` | Acceso y mantenimiento de mapas descargados. | Mantener bajo demanda; no deshabilitar si se usan mapas offline. | Nulo si ya está bajo demanda. | Las funciones de mapas sin conexión pueden fallar. |
| `XblAuthManager` | Autenticación Xbox y servicios que la requieren. | Mantener bajo demanda; comprobar Xbox, Game Pass y juegos Store antes de cualquier cambio. | Normalmente nulo si se inicia a demanda. | Inicio de sesión, Game Pass o integración Xbox pueden fallar. |
| `XblGameSave` | Sincronización de guardados Xbox. | No apagar como tweak gaming. | No se espera mejora general de FPS. | Guardados/sincronización en la nube pueden dejar de funcionar. |
| `XboxNetApiSvc` | Funciones de red Xbox. | Mantener bajo demanda; apagarlo no es una técnica válida para reducir ping. | No se espera mejora general de red o FPS. | Multijugador o funciones Xbox pueden fallar. |
| `WbioSrvc` | Windows Hello y autenticación biométrica. | Conservar si hay huella, rostro o políticas de autenticación. | No se espera mejora medible en reposo. | Huella/rostro y aplicaciones biométricas dejan de funcionar. |

La tabla describe candidatos y criterios de revisión, no una orden de desactivación. El informe muestra el estado y modo reales y clasifica cada caso como observación, medición previa, ajuste previo de indexación, revisión condicional, no aplicable o evidencia insuficiente.

## Componentes que no se deben apagar para “optimizar”

La primera versión incluye una lista preventiva con servicios críticos como Defender (`WinDefend`), Firewall (`mpssvc`), Windows Update (`wuauserv`), BITS, servicios criptográficos, Event Log, Task Scheduler, RPC, DCOM, Plug and Play, energía, DHCP, DNS Client, Network Location Awareness, WLAN AutoConfig, WMI y TrustedInstaller.

Defender, Firewall, UAC, BitLocker, TPM, Secure Boot, VBS/Memory Integrity, mitigaciones de CPU y Windows Update quedan fuera de perfiles automáticos recomendados. Tampoco se proponen servicios en masa ni cambios BCD/arranque.

## Versiones y soporte: advertencia independiente de optimización

La versión identificada es importante, pero optimizar no extiende el ciclo de soporte ni sustituye actualizaciones de seguridad:

- Windows 10 21H2 build 19044 puede ser LTSC 2021. Enterprise LTSC 2021 llega al 12-01-2027; IoT Enterprise LTSC 2021 al 13-01-2032. Las ediciones Home/Pro y Enterprise/Education de 21H2 regular finalizaron antes; no se deben confundir con LTSC.
- Windows 10 22H2 build 19045 finalizó su soporte general el 14-10-2025. Comprobar inscripción ESU y edición; las ediciones LTSC tienen ciclos distintos.
- Windows 11 21H2/22H2 y 23H2 están fuera de soporte general para sus ediciones de cliente indicadas en el ciclo de vida; migrar a una versión mantenida.
- Windows 11 24H2 Home/Pro terminó soporte el 13-10-2026; Enterprise/Education/IoT tiene fecha diferente.
- Windows 11 25H2, 26H1 y 26H2 se muestran con su fecha de fin de actualizaciones según la edición.

El informe no recomienda cambios mutantes cuando el build es desconocido. El aviso de soporte queda visible en cada informe.

## Perfiles previstos

- **Mínimo:** conservar servicios y revisar primero aplicaciones de inicio no esenciales después de medir su impacto.
- **Equilibrado:** conservar configuración administrada por Windows; revisar solo candidatos con evidencia.
- **Gaming:** no deshabilitar servicios Xbox, audio, HID, GPU, red, seguridad o actualización para perseguir FPS. Medir por juego antes/después.
- **Batería:** priorizar aplicaciones de fondo y plan de energía; conservar administración OEM, sensores, suspensión, conectividad y energía.
- **Privacidad:** separar permisos/telemetría de rendimiento. No presentar privacidad como ganancia de FPS.
- **Personalizado:** cambios individuales con snapshot real previo, explicación, consentimiento y restauración específica.

Los perfiles todavía son guía declarativa. No modifican el equipo.

## Lo que falta en M1.6

1. **Procesos y aplicaciones de inicio:** identificar StartupApproved, carpetas Startup, claves Run/RunOnce, tareas programadas, servicios por usuario, apps Store/UWP y procesos residentes. El informe de procesos actual no lee rutas ni autoruns, por lo que todavía no puede recomendar con seguridad qué ejecutables cerrar o quitar del inicio.
2. **Medición de rendimiento:** el primer baseline temporal read-only está en PR #142 mediante `system-activity-report`: CPU agregada, RAM/memoria virtual y tasas por dispositivo/interfaz. Separa alcances por plataforma y no suma capas o adaptadores virtuales. Restan mediciones de latencia/colas, energía/arranque, presión sostenida, correlación causal y comparaciones A/B persistentes antes/después.
3. **Compatibilidad precisa:** topología transitiva de dependencias, vínculos de servicios con aplicaciones y características opcionales, políticas de dominio/MDM, builds/revisiones, hardware y software instalado. La primera versión solo consulta dependencias directas del conjunto explícito de nueve servicios; no pretende resolver el grafo completo del sistema.
4. **Catálogo de acciones reversible:** captura del estado real previo, verificación posterior, rollback condicionado y conflictos con cambios externos.
5. **Supervisor M1.5 + confianza M1.4:** ninguna acción mutante se activa hasta superar esas puertas, pruebas en VM/snapshot y revisión independiente.

No se recomendará terminar un proceso solo por consumo elevado de RAM en una captura. Primero habrá que identificar publisher, ruta verificada, origen de inicio, rol del proceso, dependencias y comportamiento medido. Los componentes del sistema y de seguridad quedan protegidos.

## Toolbox / menú técnico extendido

La experiencia que SOPTRAZ toma de MiniOS es la organización de accesos por tarea, no sus binarios ni su código. La Toolbox propia se plantea con estas categorías:

| Categoría | Primeras entradas |
|---|---|
| Sistema | PC Check, informes, Administrador de tareas, Visor de eventos, Monitor de recursos, Monitor de confiabilidad, Administrador de dispositivos, Servicios |
| Mantenimiento | Configuración de almacenamiento, previsualización de temporales, papelera, reparación guiada de Windows (futura) |
| Discos | SMART, inventario, Administración de discos, Optimizar unidades, plan de preservación |
| Red | DNS, prueba TCP, adaptadores, diagnóstico Wi-Fi/Ethernet, latencia y pérdida |
| Gaming | Modo Juego, preferencias gráficas, GPU, runtimes oficiales y benchmark antes/después |
| Drivers | Inventario de proveedor/versión/firma y enlaces oficiales OEM/GPU; nunca actualizadores genéricos |
| Seguridad | Estado de Defender, Firewall, BitLocker, TPM, Secure Boot y actualizaciones (solo lectura) |
| Recuperación | Plan de rescate, medios preparados, documentación de fabricantes y procedimientos aprobados |
| Herramientas | Complementos externos opt-in con publisher, firma, versión, licencia y procedencia |

**Implementación por etapas:** primero catálogo y panel propio dentro de Field Desktop; luego un acceso liviano opcional desde Explorer; finalmente menú contextual moderno/extendido si se pueden probar instalación, actualización, desinstalación y recuperación de Explorer. El callback de Explorer solo abrirá SOPTRAZ/Toolbox, nunca ejecutará scripts, PowerShell ni acciones del sistema. La UI completa y la integración Explorer todavía no existen.

## Referencias

- [Microsoft Learn — Eventos de desencadenador de servicio](https://learn.microsoft.com/es-es/windows/win32/services/service-trigger-events).
- [Microsoft Learn — QUERY_SERVICE_CONFIGW / lpDependencies](https://learn.microsoft.com/en-us/windows/win32/api/winsvc/ns-winsvc-query_service_configw).
- [Microsoft Learn — EnumDependentServices](https://learn.microsoft.com/en-us/windows/win32/api/winsvc/nf-winsvc-enumdependentservicesw).
- [Microsoft Learn — Derechos de acceso a servicios](https://learn.microsoft.com/en-us/windows/desktop/Services/service-security-and-access-rights).
- [Microsoft Learn — Rendimiento de búsqueda de Windows](https://learn.microsoft.com/en-us/troubleshoot/windows-client/shell-experience/windows-search-performance-issues).
- [Microsoft Learn — Versiones compatibles de Windows](https://learn.microsoft.com/es-es/windows/release-health/supported-versions-windows-client).
- [Microsoft Lifecycle — Windows 10 Enterprise LTSC 2021](https://learn.microsoft.com/en-us/lifecycle/products/windows-10-enterprise-ltsc-2021).
- [Microsoft Lifecycle — Windows 10 IoT Enterprise LTSC 2021](https://learn.microsoft.com/es-es/lifecycle/products/windows-10-iot-enterprise-ltsc-2021).
- [ADR-0016 — Optimización y mantenimiento modular de Windows](../decisions/ADR-0016-windows-optimization.md).
- [Investigación MiniOS y MENU Extendido](../research/minios-and-context-menu.md).
