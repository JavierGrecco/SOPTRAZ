# SOPTRAZ — análisis competitivo, mercado y prioridades de producto

**Fecha de revisión:** 30 de diciembre de 2026  
**Base revisada:** `main` en `93ca478`; rama `feat/macos-nvme-controller-identify`, PR #142 Draft, con cambios de diagnóstico/WinPE hasta `97dca77` y el contrato inicial de autorización publicado en `c1a234a`. La CI de `c1a234a` detectó formato `gofmt` en el nuevo test; este commit lo corrige y aún requiere una matriz completa nueva.  
**Seguimiento funcional:** Issues #144, #145, #146 y #147.

## 1. Conclusión ejecutiva

SOPTRAZ tiene una base técnica coherente y una oportunidad de diferenciación real, pero **todavía no es una suite de rescate operativa comparable con las alternativas maduras**. El objetivo es llegar a esa categoría mediante motores especializados integrados y flujos propios de técnico.

SOPTRAZ debe convertirse en una **suite de rescate y soporte local, offline-first y multiplataforma**. El técnico debe poder arrancar un entorno adecuado, explorar y copiar archivos, preservar discos, recuperar datos, reparar el inicio, gestionar particiones, diagnosticar hardware y validar el regreso del sistema desde una experiencia guiada común. No necesitamos reimplementar cada motor: los proyectos maduros aportan la profundidad especializada; SOPTRAZ aporta selección de ruta, identidad del objetivo, seguridad, evidencia, aprobación, auditoría, expediente y UX.

La fortaleza actual es el diseño del núcleo y sus diagnósticos read-only, no la amplitud de herramientas externas. La actualización de mercado del 30 de diciembre confirma que varios competidores ya ofrecen medios arrancables completos; SOPTRAZ sigue construyendo ese camino. Las mayores brechas de producto son: un expediente de caso portable; flujos guiados de principio a fin; ensayos con equipos reales; paquetes externos ya adquiridos/verificados; y las tareas cotidianas aún pendientes (impresoras, drivers OEM, mantenimiento completo y baseline persistente). Identidades empresariales es una apuesta prometedora, pero todavía es investigación y arquitectura, no una capacidad operativa.

## 2. Qué existe realmente en SOPTRAZ

Conviene distinguir código que ya está en `main`, cambios que están en la PR y diseño pendiente.

| Área | En `main` | En PR #142 / cabeza `97dca77` | Lo que aún no existe |
|---|---|---|---|
| Diagnóstico del PC | `pc-check` local con sistema/recursos, procesos, servicios, batería/térmica, errores PnP y eventos según plataforma | Desktop con vista de diagnóstico y cobertura visible | Flujos guiados completos por síntoma, expediente persistente y pruebas extensivas en hardware real |
| Sistema y procesos | Informes locales y estructurados | Capturas sincronizadas de sistema/procesos y orientación; tendencias CPU/RAM/swap/disco/red | Tendencia de E/S por proceso en la revisión, sesiones persistentes, perfiles medidos y comparación formal antes/después |
| Eventos | Windows Event Log, macOS Unified Logging/Diagnostic Reports y Linux journal, con coberturas distintas | Vista de Desktop y reutilización en diagnóstico | Correlación amplia y explicaciones por familia de fallos/driver/servicio en todos los SO |
| GPU | Inventario gráfico nativo y señales por plataforma | PDH GPU Engine por proceso en Windows y DRM fdinfo en Linux; macOS no soporta actualmente muestreo por proceso | Telemetría completa universal, tendencias GPU por motor en el baseline y ensayos variados por driver |
| Almacenamiento | Parsers SMART/NVMe/VPD y varios adaptadores de inventario; plan de preservación y validación de recuperación | Investigación de identidad física macOS/NVMe y controles conservadores | Identidad física universal, smartmontools empaquetado/ejecutable, self-tests o rescate automatizado |
| Limpieza | No hay limpieza general en `main` | `cleanup-report` CLI/Desktop read-only sobre raíz temporal privada verificable; no lee contenidos ni elimina | Ensayos nativos ACL/filesystem y cualquier borrado futuro con preview, protección TOCTOU, autorización y rollback |
| Optimización | No existe intervención automática | Informes read-only de servicios/inicio Windows y página Mantenimiento | Recomendaciones completas para todas las versiones/builds, medición antes/después y cambios autorizados |
| Toolbox | No está integrada en `main` | Catálogo Desktop por tareas, estados y Tool Packs; analiza temporales | Catálogo OEM ejecutable, impresoras completas, packs externos instalados |
| Identidades | No hay conector de directorios | La Toolbox muestra la vertical como planificada | Adaptadores AD DS, Entra, Samba, FreeIPA, LDAP y diagnósticos de cliente |
| Paquetes offline | Contratos y arquitectura de confianza disponibles | osquery 5.24.1 y smartmontools 7.5 tienen versiones/assets o fuentes fijados en lock | Bytes upstream importados, firmas verificadas, builds por target, SBOM/NOTICE y packs listos para uso |
| Desktop | No está integrado en `main` | Prototipo Wails con Resumen, Diagnóstico, Procesos, Actividad, Orientación, Seguridad, Mantenimiento y Toolbox; CI general/Desktop pasó en las cuatro matrices | Instaladores firmados, actualizador offline probado, pruebas de usuario, pruebas de campo y acabado final de producto |
| Casos e informes para cliente | Comandos texto/JSON y reportes por módulo | No existe todavía expediente transversal de caso | Paquete portable con timeline, evidencias, redacción, hashes, informe HTML y traspaso entre técnicos |

**Historial de CI:** el commit `e920ef3` había aprobado la matriz general y Desktop en Windows, Linux, macOS ARM e Intel. Eso es histórico y no debe confundirse con la cabeza más reciente. En `c1a234a` el Race Detector y la higiene de rama aprobaron, pero `gofmt` detuvo los jobs Go antes de los tests de dominio; se corrigió en el commit posterior. La aceptación de producto sigue requiriendo ensayos en equipos reales.

## 3. Comparación con herramientas profesionales

La comparación se realiza por trabajo principal, no por una puntuación global: no sería justo comparar una ISO de rescate con un agente de seguridad o una consola de Active Directory.

| Proyecto / herramienta | Dónde tiene profundidad hoy | Diferencia respecto de SOPTRAZ | Decisión recomendada |
|---|---|---|---|
| Hiren's BootCD PE | Windows 11 PE x64 v2.0.3 (29-12-2026), ISO de 4,40 GB con un catálogo amplio de herramientas para backup, recuperación de datos, BCD/EFI, particiones, drivers, red, inventario y hardware; incluye HWiNFO, CrystalDiskInfo, DMDE, TestDisk, Recuva, AOMEI, Macrium y otras | Es una suite arrancable Windows lista para uso; SOPTRAZ aún no ha generado ni arrancado su ISO WinPE y no tiene ese catálogo de rescate integrado | Referencia de amplitud y compatibilidad. Evaluar cada herramienta y licencia por separado; no copiar la ISO ni asumir redistribución |
| Microsoft Sysinternals | Diagnóstico profundo de procesos, archivos, Registro, inicio, servicios, memoria y red (Process Monitor, Process Explorer, Autoruns, RAMMap, TCPView, ProcDump) | Tiene instrumentación de bajo nivel que SOPTRAZ todavía no iguala. SOPTRAZ busca traducir señales de varias fuentes a un informe común y guiado | Estudiar resultados y UX. No clonar utilidades ni empaquetar binarios sin revisar términos de redistribución; preferir adaptadores nativos y contratos |
| HWiNFO | Inventario exhaustivo de hardware, sensores en tiempo real y reportes detallados en Windows/WinPE/DOS | Tiene una profundidad de sensores y modelos muy superior a lo que SOPTRAZ declara actualmente; no es una consola común de Windows/macOS/Linux | Referencia para matriz de sensores y hardware. No inventar temperaturas/frecuencias ni asumir que todos los equipos exponen los mismos sensores |
| CrystalDiskInfo | Lecturas SMART, temperatura, firmware, interfaz, horas de encendido y estado de salud en HDD/SSD/NVMe compatibles, principalmente Windows | SOPTRAZ conserva parsers y evidencia SMART, pero todavía no ofrece un monitor equivalente con cobertura real completa ni una interfaz de salud de discos madura | Usar como referencia funcional; desarrollar smartmontools verificado y validar controladores USB/RAID/NVMe sin convertir una lectura parcial en “saludable” |
| smartmontools | Herramientas multiplataforma ATA/SCSI/NVMe para consulta SMART mediante smartctl y monitorización con smartd | Es un motor de bajo nivel; no es por sí mismo un asistente guiado para técnicos junior | Incorporar smartctl-only como Tool Pack verificado después de firma, licencias, SBOM, builds y supervisor. No habilitar smartd en la primera fase |
| SystemRescue | Live Linux con GParted/Parted, GNU ddrescue, FSArchiver, TestDisk y utilidades de filesystem/red; permite trabajar fuera del SO instalado y recuperar discos con bloques defectuosos | SOPTRAZ no ofrece un live Linux, rescate por bloques dañados ni un executor de particiones equivalente | Integrar/adaptar componentes maduros como Tool Packs con licencias, hashes, identidad física, destino y preservación independientes |
| Fleet + osquery | Gestión centralizada de flotas, consultas SQL, inventario, reportes y políticas sobre endpoints enrolados | Resuelve inventario y cumplimiento recurrente de una flota; no es un kit USB de reparación offline | Usar osquery como fuente especializada en perfiles de consultas allowlisted y, más adelante, exportar/integrar inventario; no construir un servidor Fleet dentro de Field |
| Wazuh | Agente/manager de seguridad, logs, inventario, FIM, evaluación de configuración y vulnerabilidades | Es una plataforma de seguridad y monitoreo continuo con backend central. SOPTRAZ tiene diagnóstico local y postura/auditoría acotada, no SIEM/XDR | Complemento opcional mediante informes/exportación; no competir como SIEM ni desplegar un agente persistente dentro del kit |
| GLPI Agent | Inventario hardware/software, descubrimiento de red, ejecución de tareas y comunicación con servidor GLPI | Atiende inventario de activos y administración central; SOPTRAZ no mantiene CMDB ni despliega software | Diseñar exportación de inventario/caso a GLPI, CSV/JSON u otras CMDB antes de intentar ser un ITAM |
| ManageEngine ADManager Plus | Ciclo de vida AD/Microsoft 365, resets, desbloqueos, membresías, operaciones masivas, delegación por OU, auditoría y flujos de aprobación | Tiene operaciones empresariales maduras que SOPTRAZ aún no implementa; se orienta a la administración central y recurrente | Estudiar flujos de delegación/aprobación. SOPTRAZ debe empezar por diagnóstico local read-only y acciones puntuales, no replicar automatizaciones masivas |
| BloodHound | Grafo de relaciones y rutas de privilegios en Active Directory/Entra y otras fuentes | Profundidad de grafo de privilegios y attack paths no presente en SOPTRAZ | Integrarlo conceptualmente como referencia de análisis; no recrear el motor de ataque paths en la primera entrega ni ejecutar colecciones no autorizadas |
| PingCastle / Purple Knight | Evaluación de postura y configuración de AD, indicadores de seguridad y recomendaciones | Son evaluadores especializados; SOPTRAZ aún no audita todo AD, Entra, PKI, trusts ni relaciones de privilegio | Estudiar las categorías de chequeo, mantener licencia/procedencia separada y empezar con evidencia y cobertura read-only |

Fuentes oficiales para el alcance funcional: Hiren's publica su v2.0.0 PE con herramientas de recuperación y diagnóstico; Microsoft documenta la profundidad de Process Monitor y la Suite Sysinternals; HWiNFO describe inventario/sensores/reportes; CrystalDiskInfo documenta SMART/estado de salud; smartmontools cubre ATA/SCSI/NVMe en múltiples sistemas; Fleet, Wazuh y GLPI explican sus modelos de agente/servidor; ManageEngine describe delegación y flujos; SpecterOps describe BloodHound como análisis de relaciones y caminos de privilegios. Enlaces directos:
- https://www.hirensbootcd.org/download/
- https://learn.microsoft.com/sysinternals/downloads/sysinternals-suite
- https://learn.microsoft.com/sysinternals/downloads/procmon
- https://www.hwinfo.com/about-software/
- https://crystalmark.info/en/software/CrystalDiskInfo/
- https://www.smartmontools.org/static/doxygen/
- https://fleetdm.com/docs/get-started/anatomy
- https://documentation.wazuh.com/current/user-manual/capabilities/index.html
- https://www.glpi-project.org/
- https://www.manageengine.com/products/ad-manager/active-directory-user-management.html
- https://www.manageengine.com/products/ad-manager/delegate-active-directory-user-management.html
- https://github.com/SpecterOps/BloodHound

## 3.1 Actualización del mercado de rescate y recuperación — 30 de diciembre de 2026

La comparación actualizada modifica el orden de prioridades: Hiren's BootCD PE v2.0.3 se publicó el 29 de diciembre de 2026 y declara un entorno Windows 11 PE x64; su ISO oficial ocupa 4,40 GB e incluye un catálogo amplio de utilidades. Su lista oficial incluye backup/imagen/clonación, recuperación (DMDE, PhotoRec, TestDisk, Recuva), particionado (AOMEI Partition Assistant, DiskGenius, DiskPart), drivers, BCD, inventario, pruebas de hardware, navegador y red/Wi-Fi. No es correcto afirmar que SOPTRAZ ya cubre ese alcance.

| Alternativa | Capacidad demostrada por el proyecto | Dónde SOPTRAZ todavía no llega |
|---|---|---|
| **Hiren's BootCD PE 2.0.3** | Windows 11 PE, drivers de storage/Wi-Fi/Bluetooth, recuperación de datos, particiones, backup y clonación, BCD/EFI, drivers e inventario; v2.0.3 añade soporte para más adaptadores Wi-Fi 6/7, Intel VMD y controladores recientes | SOPTRAZ WinPE es todavía una consola de texto; la ISO no fue generada ni arrancada en laboratorio. No hay entorno de escritorio ni catálogo de herramientas de rescate listo |
| **SystemRescue** | Live Linux con GParted/Parted, GNU ddrescue, fsarchiver, herramientas de filesystem, red y soporte de ext4, XFS, Btrfs, VFAT y NTFS | SOPTRAZ no tiene aún un live Linux y no ejecuta ddrescue ni un motor de recuperación de bloques de madurez equivalente |
| **Rescuezilla** | GUI basada en Ubuntu, imágenes y clonación interoperables con Clonezilla, acceso a archivos de equipos que no arrancan, recuperación de archivos, red/internet y edición gráfica de particiones | SOPTRAZ aún no crea/restaura imágenes completas, no tiene GUI de rescate arrancable ni copia/restaura directorios de forma completa desde WinPE |
| **Ventoy 1.1.19** | Arranca ISO/WIM/IMG/VHD(x)/EFI; BIOS legado y UEFI x86/ARM64; Secure Boot, persistencia y amplio catálogo de imágenes probadas | No es un motor de diagnóstico o reparación, pero su capa de arranque multi-ISO es más madura que el builder actual de SOPTRAZ. Conviene evaluar compatibilidad/adaptación sin delegar en Ventoy la lógica de rescate |
| **Macrium Reflect X** | Medio PE/RE para restaurar discos, particiones e imágenes, incluso cuando Windows no arranca; licencia de técnico para recuperación en hardware original o de reemplazo | SOPTRAZ no implementa aún imaging bare-metal ni restauración completa de imágenes |
| **Acronis True Image / Cyber Protect** | Medio arrancable Linux o WinPE/WinRE; recuperación de SO, backup offline, despliegue bare-metal y creación de volúmenes; la documentación 2026 contempla medios Linux, WinPE y WinRE | SOPTRAZ no tiene todavía backup de imagen de disco ni bare-metal restore. Su foco es más amplio que imaging, pero ese camino sigue pendiente |

La principal lección no es copiar el catálogo de Hiren's. Es cerrar los flujos esenciales que el técnico necesita en el peor escenario: iniciar un equipo sin SO, identificar sin ambigüedad los discos, preservar datos, inspeccionar instalaciones, reparar el arranque, restaurar drivers/datos, administrar particiones e instalar un SO validando el primer arranque.

**Diferencia entre arquitectura y producto operativo:** el código puede tener el modelo correcto, pero la capacidad solo cuenta como terminada cuando se construye la ISO, arranca en VM y hardware, reconoce adaptadores representativos, completa las operaciones y valida el resultado. Una prueba unitaria no sustituye esa aceptación.

Fuentes oficiales revisadas el 30-12-2026:
- Hiren's BootCD PE v2.0.3 (29-12-2026): https://www.hirensbootcd.org/changelog/ y https://www.hirensbootcd.org/download/
- SystemRescue, herramientas y particionado: https://www.system-rescue.org/System-tools/ y https://www.system-rescue.org/disk-partitioning/Standard-partitioning-tools/
- Rescuezilla, funciones: https://rescuezilla.com/features
- Ventoy 1.1.19 y arquitecturas/formatos: https://www.ventoy.net/en/
- Macrium Reflect X, restauración desde Rescue Media: https://kbx.macrium.com/macrium-reflect-x/restoring-images-using-the-rescue-media
- Acronis True Image 2026, medios recuperables: https://www.acronis.com/en/support/documentation/ATI2026/14041.html

## 4. Qué están pidiendo y sufriendo técnicos en comunidades

Se revisaron hilos públicos de Reddit de r/sysadmin, r/macsysadmin, r/linuxadmin, r/msp y comunidades relacionadas. Son ejemplos cualitativos, no una encuesta representativa ni una medición de frecuencia del mercado. Aun así, repiten problemas que encajan con la propuesta de Field:

| Problema observado | Ejemplo público y fecha del hilo | Lo que debería hacer SOPTRAZ |
|---|---|---|
| Directorios acumulados, cuentas no dadas de baja, grupos y GPO desordenados | Administrador que encuentra unas 2.300 cuentas, 3.000 grupos y 200 cuentas de servicio con años sin limpieza (r/sysadmin, 8 abr 2026) | Inventario, antigüedad, last logon según cobertura, grupos anidados, cuentas de servicio, privilegios y recomendación de ciclo de vida; no borrar por antigüedad sin revisión |
| Diagnóstico que explique si el fallo está en el cliente Linux o en AD | Administrador con SSSD/realmd que pierde autenticación, SPN/secure channel y visibilidad limitada desde Linux (r/linuxadmin, dic 2022); un hilo de 27 abr 2026 describe demoras de login local cuando no llega al Global Catalog | Correlacionar DNS SRV, hora/Kerberos, SSSD status/logs, GC/DC reachability, cache/offline state y mostrar qué se comprobó en cliente vs qué necesita confirmar el equipo AD |
| SSO macOS y Kerberos no funcionan igual en todas las aplicaciones | Hilos Platform SSO/Edge y Kerberos SMB muestran diferencias entre políticas gestionadas a nivel usuario/equipo y tickets SMB (r/macsysadmin, mar/may 2026) | Diagnosticar proveedor, perfil MDM, estado Platform SSO, ticket Kerberos, DNS/SPN y aplicación; no concluir que “el Mac está unido al dominio” ni recomendar rebind como solución universal |
| Colas y servidores de impresión presentan fallos intermitentes | Caso de primer trabajo del día que falla tras inactividad en varias impresoras (r/sysadmin, 2 mar 2026), además de hilos sobre colas, drivers, GPO y servidores de impresión | Inspección read-only de cola, trabajos, servicio, driver, puerto, eventos PrintService, identidad/credenciales y conectividad antes de cancelar trabajos o reiniciar servicios |
| Windows Update falla durante meses pese a intentos genéricos | Caso de actualizaciones acumulativas fallidas y múltiples intentos DISM/SFC/reset de componentes (r/sysadmin, 17 ago 2026) | Diagnosticar primero HRESULT, CBS/WindowsUpdate logs, servicing stack, espacio, hora, servicios/dependencias y reinicios pendientes; plan de reparación con impacto visible, no repetir recetas a ciegas |
| Inventario de activos incompleto | Equipo de IT que reporta falta de inventario formal para alrededor de 6.000 dispositivos (r/ITManagers, 5 feb 2026) | Exportación limpia de inventario/caso hacia GLPI/CMDB; no intentar reemplazar una plataforma ITAM central con una app USB |
| Los técnicos no quieren otra herramienta que añada pasos y notas inútiles | Debate MSP sobre IA/documentación de tickets: el cambio de hábito y la fricción entre aplicaciones perjudican adopción; se expresa cautela ante la remediación automática (r/msp, 19 nov 2025) | Integrar el expediente dentro del propio flujo de diagnóstico, generar informe automáticamente desde las capturas y exigir aprobación real, no un clic de “aceptar” sin contexto |

Enlaces a los hilos:
- https://www.reddit.com/r/sysadmin/comments/1sfm8vh/new_job_ad_is_a_mess_is_this_normal/
- https://www.reddit.com/r/linuxadmin/comments/1sx21vj/slow_local_user_login_when_sssd_is_configured_and/
- https://www.reddit.com/r/macsysadmin/comments/1rornek/platform_sso_kerberos_with_ms_edge/
- https://www.reddit.com/r/activedirectory/comments/1h7qt4j/dfs_and_macos_platform_sso_cloud_kerberos/
- https://www.reddit.com/r/sysadmin/comments/1riwnvm/first_print_job_of_the_day_fails_for_everyone/
- https://www.reddit.com/r/sysadmin/comments/1vqe03o/windows_updates_error/
- https://www.reddit.com/r/ITManagers/comments/1qwe5bl/lacking_proper_asset_inventory/
- https://www.reddit.com/r/msp/comments/1p18l85/has_anyone_actually_succeeded_with_aiautomated/

## 5. Evaluación de SOPTRAZ por dimensión

| Dimensión | Estado actual | Qué falta para poder competir |
|---|---|---|
| Diagnóstico local multiplataforma | Base real en Go, adaptadores nativos y estados parciales explícitos | Mayor profundidad por OS/version/hardware, más pruebas de campo y guías por síntoma |
| Evidencia y confianza | Buen enfoque: fuentes, límites, unknown/partial, reportes JSON, auditoría y controles de ejecución | Expediente transversal, timeline, exportación verificable y retención |
| Offline y portabilidad | Objetivo arquitectónico y CLI independiente de Hub | Construcción real del Field USB Kit, desktop portable, packs firmados disponibles e importación offline probada |
| Rendimiento | CPU/RAM/swap y tendencias de disco/red en la rama actual | E/S por proceso, GPU comparable, sesiones persistentes, perfiles de uso y antes/después |
| Mantenimiento | Limpieza de temporales read-only; inspección Windows de servicio/inicio en PR | Diagnóstico de Windows Update, impresión, drivers OEM, vista previa y acciones puntuales autorizadas |
| Almacenamiento y recuperación | Parsers, inventario, plan de preservación y gates de seguridad | Identidad física fiable, smartctl verificado, lab de medios/controladores y runner seguro futuro |
| Identidad empresarial | Investigación sólida de modelos/providers y riesgos | Primer AD DS read-only en laboratorio; Entra separado; luego Samba/FreeIPA; matriz de capacidades y pruebas reales |
| Interfaz de usuario | Prototipo Desktop con CI aprobado en el PR | Instalación/actualización, pruebas de usabilidad con técnicos junior, accesibilidad, idioma y manejo de errores |
| Integración empresarial | Arquitectura Field/Hub y modelo de paquetes | Conectores/exportaciones a GLPI/Fleet/CMDB/PSA; no construir todas esas plataformas desde cero |

### Qué tan bueno es hoy

- **Como núcleo de ingeniería:** tiene una base prometedora: modularidad, adaptadores nativos, pruebas, reglas de seguridad y honestidad sobre datos desconocidos. Eso es más serio que un menú de scripts.
- **Como herramienta de uso diario:** ya puede aportar informes útiles desde la CLI; el prototipo Desktop acerca el flujo visual, pero gran parte de mantenimiento, drivers, impresoras y packs aún está en desarrollo.
- **Como producto comercial listo para reemplazar herramientas profesionales:** todavía no. Faltan profundidad especializada, ensayos de campo, empaquetado portable completo, workflows integrados y una experiencia de caso que ahorre trabajo de verdad.
- **Como propuesta diferenciada:** tiene sentido concentrarse en técnicos de campo, talleres, soporte SMB y equipos mixtos Windows/macOS/Linux que necesitan trabajar sin depender de una consola central o Internet, y entregar evidencia clara a otro técnico o al responsable de IT.

### Veredicto de posicionamiento

- **¿Sobresale hoy frente al mercado?** No como suite de rescate operativo. Hiren's, SystemRescue, Rescuezilla, Ventoy, Macrium y Acronis resuelven flujos concretos que SOPTRAZ todavía no completa.
- **¿Es atractivo como propuesta?** Sí, para talleres, técnicos de campo y soporte de entornos mixtos, por la unión prevista de diagnóstico local, expediente, evidencia, intervención controlada y uso offline. Es una propuesta diferenciable, no una ventaja competitiva ya demostrada.
- **¿Resuelve lo que promete resolver?** La capa de diagnóstico inicial sí aporta valor, dentro de sus límites. La promesa fuerte de arrancar un PC, rescatar, reparar, particionar, reinstalar y dejarlo operativo todavía no está cumplida.
- **¿Qué tendría que cambiar para sobresalir?** Completar y probar de punta a punta cuatro flujos: (1) PC lento/mantenimiento real, (2) PC que no inicia/Field Rescue, (3) backup → reinstalación → restauración de datos/drivers/aplicaciones, (4) particiones/dual-boot con arranque verificado. La experiencia de técnico debe orquestarlos en un solo expediente, con un modo experto para asumir riesgos anulables.

## 6. Qué conviene construir nosotros y qué no

### Construir como núcleo SOPTRAZ

1. **Expediente técnico local (Issue #147):** abrir caso, elegir síntoma, ejecutar recolectores existentes, reunir la línea temporal, anotar fuentes y límites, registrar intervenciones y exportar un paquete portable versionado con JSON + HTML autocontenido + hashes + vista previa de privacidad. No guardar secretos ni sincronizar automáticamente.
2. **Asistentes por síntoma:** PC lenta, arranque lento, aplicación bloqueada, disco ocupado, memoria/swap, problema gráfico, batería/temperatura, impresora y autenticación. Cada camino debe decir qué mide, por qué lo mide, qué evidencia falta y cuál es el próximo test.
3. **Motor de recomendaciones versionado:** reglas deterministic-first, explicables, con OS/build/modelo, fuente, impacto, contraindicación y rollback. La IA puede explicar/resumir evidence refs; no decide ni ejecuta reparaciones por sí sola.
4. **Baseline y comparación antes/después:** mismo equipo, escenario, energía, versión, fuente y ventana; mostrar deltas, rango y comparabilidad. No afirmar mejoras sin muestras válidas.
5. **Mantenimiento seguro:** Windows Update health, servicios/inicio, limpieza, impresoras y drivers OEM con lectura antes que escritura; catálogo de drivers con publisher/firma, hardware ID, build, arquitectura, release notes y rollback.

### Integrar con criterio

- osquery/smartctl como motores con adaptadores estrechos y Tool Packs offline verificados.
- GLPI/Fleet/Snipe-IT/Wazuh como destinos opcionales de informes/inventario; no copiar sus servidores ni sus agentes.
- Sysinternals, HWiNFO, CrystalDiskInfo, Hiren's y SystemRescue como referencias o medios opcionales separados, siempre con licencia/procedencia y versión verificadas.
- ADManager Plus, BloodHound, PingCastle y Purple Knight como referencias para tareas de identidad/postura; conectar providers propios en vez de distribuir sus binarios.

### No perseguir ahora

- Un RMM/MDM completo, PSA/ticketing, CMDB central, SIEM/XDR o un reemplazo universal de RSAT.
- Un lanzador de scripts/binaries arbitrarios.
- Benchmark/stress-test automático en cada PC.
- Instalación de drivers genéricos o BIOS/firmware automáticos.
- Borrado de archivos sin preview, TOCTOU, consentimiento y rollback.
- Integrar todas las utilidades de una ISO de rescate en la app principal.

## 7. Prioridades recomendadas

| Prioridad | Entrega | Razón |
|---|---|---|
| P0 | Cerrar aceptación de la rama y probar el primer medio WinPE en VM/laboratorio | No llamar operativo a un entorno que aún no se ha construido y arrancado |
| P1 | **Field Rescue Suite (Issue #148):** WinPE Windows-first, interfaz guiada, explorador y copia verificada de archivos, captura/restauración de drivers y datos | Es el flujo de emergencia que distingue una suite de rescate de una suite de diagnóstico |
| P2 | Reparación puntual Windows: EFI/BCD/MBR, DISM/SFC, servicing, Registro offline y System Restore | Convertir evidencia offline en reparación real con backup, autorización específica y prueba de arranque |
| P3 | Recuperación de datos/particiones: imagen con ddrescue si el medio falla, TestDisk/PhotoRec sobre imagen y GParted/SystemRescue | Reutilizar motores maduros y preservar el origen; depende de #136 y Tool Packs |
| P4 | Imaging/clonado y migración bare-metal: Rescuezilla/Clonezilla; comerciales solo BYOL | Añadir recuperación y migración de discos sin redistribuir licencias comerciales |
| P5 | Diagnóstico hardware desde el medio: smartctl/SMART, Memtest86+ y diagnósticos OEM | Investigar fallos físicos antes de ejecutar reparaciones de software |
| P6 | Releases portables firmadas (GoReleaser) para Field Core | El técnico debe descargar binarios utilizables sin instalar Go ni clonar el repositorio |
| P7 | Expediente portable (#147), baseline (#146), impresoras/Windows Update/drivers OEM | Unificar trabajo cotidiano en casos reproducibles y entregables |
| P8 | Tool Packs restantes, AD DS (#145) y conectores GLPI/Fleet/PSA | Ampliar el alcance después de consolidar Field y Rescue |

## 8. Criterios para demostrar competitividad

Antes de afirmar que SOPTRAZ está listo para uso profesional generalizado, medir:

- Tiempo hasta un primer informe útil en escenarios comunes (PC lento, disco saturado, Windows Update, impresión, login de dominio).
- Porcentaje de fuentes completas/parciales/no soportadas, con la razón visible.
- Porcentaje de observaciones reproducibles y trazables a eventos/mediciones concretos.
- Casos de falso positivo y de recomendación insegura; objetivo: cero acciones sin autorización ni fuente válida.
- Reproducibilidad entre Windows 10/11 y builds Server definidos, macOS ARM/Intel, Ubuntu y otras distribuciones elegidas.
- Ensayos reales de SSD/NVMe/USB/RAID, impresoras, drivers, energía y SSO empresarial.
- Prueba con técnicos junior: pueden identificar el próximo paso sin conocer cada consola y sin ocultar datos al especialista.

**Regla de producto:** no competir por cantidad de botones ni herramientas empaquetadas. Competir por llegar a un diagnóstico respaldado, mostrar incertidumbres y entregar un caso que otro técnico pueda continuar sin empezar de cero.