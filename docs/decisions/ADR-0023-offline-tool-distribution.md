# ADR-0023: Paquetes de herramientas completamente offline para SOPTRAZ Field

- Estado: aceptada como dirección de distribución; importación offline y política de uso de artefactos previamente verificados pendientes de implementación/revisión (Issue #121).
- Fecha: 2026-12-01
- Relacionada: ADR-0007 (integrar herramientas maduras), ADR-0015 (TUF), ADR-0019 (verificación offline), ADR-0020 (tiempo confiable), ADR-0022 (materialización privada), Issue #120 (Field v0.1), Issue #121 (paquetes offline).

## Contexto

La estrategia de producto exige que Field sea una herramienta real para técnicos, utilizable en equipos sin conexión. Una app que necesita descargar osquery, smartctl, diagnóstico de red, documentación o dependencias en el momento de uso no cumple ese objetivo.

SOPTRAZ ya adopta software externo, pero la situación actual debe quedar clara: go-tuf v2.6.0 sí está integrado como biblioteca de confianza; osquery, smartmontools, iperf2/3, System Informer, Sysinternals, Wireshark y las distribuciones de rescate son candidatos documentados, no herramientas ejecutables incorporadas a Field. Además, Sysinternals tiene términos que prohíben redistribuir las utilidades con software de terceros sin permiso.

Copiar todos los repositorios en el árbol principal sería una mala forma de integrar: duplica historias y dependencias, dificulta actualizar upstream, aumenta superficie y tamaño, y no resuelve por sí solo la firma ni la licencia. Tampoco basta con un hash no autenticado dentro del mismo paquete.

## Alternativas

1. **Instalador monolítico con todo embebido:** descartado. Duplica assets para todas las plataformas, hace cada actualización más pesada y mezcla Field, herramientas, ISOs y modelos.
2. **Descargar dependencias en el primer uso:** descartado como camino normal. Rompe el requisito offline y puede dejar al técnico sin utilidades en el cliente.
3. **Copiar/forquear los proyectos upstream dentro del repo SOPTRAZ:** descartado como práctica por defecto. Solo se forkea cuando una corrección propia es imprescindible y tiene licencia/mantenimiento documentados.
4. **Packs de artefactos upstream separados, versionados y autenticados, importables online u offline:** seleccionado. SOPTRAZ contiene contratos, perfiles, adaptadores, parsers, evidencia y UX; los packs llevan los binarios, dependencias, fuente/licencias, SBOM y documentación necesaria para su uso desconectado.

## Decisión

### 1. Cuatro componentes de distribución

- **Field Core:** aplicación, UI, almacenamiento local, auditoría, herramientas nativas y documentación base; sin dependencia obligatoria de red.
- **Field Offline Tool Pack:** utilidades externas por SO/arquitectura, sus bibliotecas, perfiles, query packs, licencias/NOTICE, fuentes cuando se requieran, SBOM y documentación.
- **Field Recovery Media:** ISO/USB de rescate con ciclo y permisos propios, separado de la aplicación.
- **Field Local AI Pack:** runtime y pesos de modelos locales opcionales, separados por tamaño/licencia; nunca requeridos para diagnósticos.

Cada release se distribuye como artefactos versionados por plataforma. Los binarios grandes no se agregan al historial Git del código.

### 2. TUF como autoridad de procedencia

- La raíz TUF se fija/provisiona por un canal independiente, no por el mismo paquete que se intenta autenticar.
- El pack, su manifiesto, los targets y los perfiles se enlazan a metadata firmada; los hashes se obtienen de TUF, no se confía en un SHA copiado junto al binario.
- La importación valida metadata, descriptor, longitud, conjunto de hashes firmado, plataforma, arquitectura y licencia; la extracción es transaccional, privada, confinada y no sigue links.
- El resolver revalida el archivo instalado, su identidad y los hashes antes de entregarlo al supervisor.
- No se introduce un esquema de firma propietario para sustituir TUF. La firma de releases de SOPTRAZ puede atestiguar el paquete de distribución, pero no reemplaza la validación del upstream.
- No se ejecuta ningún proceso externo hasta que M1.4/M1.5 y las puertas por SO se cierren.

### 3. Distribución GPL y licencias restrictivas

- Para Apache/MIT/BSD: conservar LICENSE/NOTICE y atribuciones, revisar todas las dependencias y restricciones de marcas/firmas.
- Para GPL: incluir el código fuente correspondiente o satisfacer formalmente la obligación aplicable, conservar licencia/copyright y documentar parches/herramientas de build. Se debe revisar el árbol real de dependencias, no inferir licencia uniforme por la página principal.
- Para componentes propietarios sin permiso de redistribución: excluirlos del paquete y elegir alternativa abierta. Sysinternals queda fuera; System Informer es alternativa candidata MIT para Windows, pendiente de revisar el driver y sus componentes.
- Cada herramienta declara licencia por componente, origen, versión, archivos de licencia, fuente correspondiente, SBOM, firma/verificación, arquitectura y mantenimiento. Un escáner SPDX es necesario pero no sustituye revisión humana.

### 4. Primera selección del Tool Pack

1. **osquery 5.24.1 como referencia inicial:** seleccionar explícitamente su opción Apache-2.0; ejecutar CLI standalone con query packs locales de solo lectura. No habilitar daemon, extensiones o SQL libre para v0.1. La release consultada publica assets para Windows x64/ARM64, Linux x64/ARM64 y macOS ARM64.
2. **smartmontools 7.5:** empaquetar `smartctl` (no `smartd`) con salida JSON y perfiles de lectura para ATA/SATA, SCSI/SAS y NVMe. GPL-2.0: conservar fuente correspondiente y avisos. No ejecutar self-tests ni comandos de escritura.
3. **iperf2:** candidato para throughput porque la FAQ de iperf3 indica que iperf3 no está oficialmente soportado en Windows y recomienda iperf2. Se debe auditar la licencia por archivo/componente y construir/probar un set reproducible por arquitectura antes de incorporarlo. Las pruebas requieren peer local explícito y generan tráfico.
4. **System Informer:** alternativa abierta a parte de Sysinternals; su licencia declarada es MIT. La versión 4.0 incorpora driver kernel y OnlineChecks, por lo que no entra en el pack base hasta que se auditen componentes, firmas, privilegios y un perfil offline sin tráfico externo.
5. **Wireshark/TShark:** pack avanzado posterior; GPLv2 y, en Windows, revisar Npcap por separado. Capturas requieren consentimiento, filtrado, cuotas, permisos y redacción.
6. **Ventoy/SystemRescue/Rescuezilla:** paquete Recovery separado. Preservar la licencia de cada proyecto y todos los componentes de las imágenes; no integrarlos al instalador Field principal.
7. **Sysinternals:** excluido de redistribución; no hay excepción por ser freeware.

Las versiones indicadas son referencias de investigación, no un lock de releases ni una aprobación automática. Cada paquete release fijará sus propias versiones/digests y pruebas.

### 5. Modo offline y distinción de operaciones

La verificación actual no habilita todavía el caso de uso completo:

- `OfflineCatalogVerifier.VerifyDescriptor` realiza replay local sin red, pero exige un `FreshBatch` obtenido previamente. El proveedor Roughtime sigue experimental y su provisionamiento de producción está pendiente.
- La materialización privada del PR #109 es un cambio separado, sigue en draft y Windows continúa fail-closed.
- No hay runner ni lanzamiento de procesos en `main`.

Se deben diferenciar dos políticas:

- **Adquisición de nuevos packs/actualizaciones:** debe validar firma, expiración, high-water, procedencia y compatibilidad con el nivel de confianza definido para instalar o actualizar.
- **Uso de binarios ya importados en un equipo aislado:** debe poder validar nuevamente sus bytes/hash e identidad sin descargar nada. Para metadata temporal que ya fue aceptada, la política de último estado conocido debe indicar claramente que no se comprobaron revocaciones/actualizaciones posteriores. Debe guardar revisión de confianza y fecha de última verificación. El uso offline read-only puede tener un límite de riesgo distinto al de instalar drivers, reparar o modificar el equipo.

No se puede reemplazar `FreshBatch` con la hora local, con un timestamp SQLite o con una marca que el propio archivo del pack aporte. Issue #121 debe definir el recibo local de confianza, persistencia, restauración, degradación visible y límite de uso offline. No habilitar el modo hasta revisión de seguridad.

### 6. Límites de disponibilidad

- Un diagnóstico puede funcionar offline, aunque la señal de red necesite el router, un peer o LAN local. No se afirma que throughput funcione sin un segundo extremo.
- No se espera obtener reputación antivirus online, geolocalización externa, cloud inventory o revocaciones recién publicadas sin conectividad. Se muestra explícitamente qué parte del resultado depende de Internet.
- Una herramienta no disponible para un OS/arquitectura se marca `unsupported`; no se descarga un build comunitario no auditado como sustitución automática.

## Consecuencias

**Positivas**
- El técnico recibe un kit preparado antes de salir a campo y no pierde capacidad por falta de Internet.
- El código SOPTRAZ mantiene un núcleo pequeño y actualizable, mientras que cada motor upstream conserva su ciclo de releases.
- Las versiones, licencias, fuentes, SBOM y procedimientos de rollback quedan vinculados al paquete exacto.
- Los resultados de herramientas distintas pueden presentarse con un formato común sin reimplementar sus motores.

**Costos y límites**
- Habrá varios artefactos por plataforma/arquitectura y un proceso de release más exigente.
- GPL y dependencias nativas requieren fuentes/avisos y revisión real.
- El modo offline de uso de artefactos aceptados requiere una decisión explícita de frescura/último estado conocido; no está resuelto por el replay local actual.
- La compatibilidad de SMART depende de controladores, puentes USB/RAID y permisos; la ausencia de datos no equivale a salud.
- System Informer, Wireshark y Recovery requieren gates separados por driver, captura, escritura de discos y tamaño.

## Criterios de aceptación

- Un instalador Field Core y Tool Pack separado, con releases fijadas para cada plataforma soportada.
- Importar desde USB sin red, verificar trust/procedencia y promover sin paths inseguros.
- Usar osquery + query packs y smartctl + perfiles JSON localmente después de desconectar/reiniciar.
- No realizar DNS/HTTP/socket externos durante los perfiles offline; se exceptúan solo las pruebas de red que el técnico inicia y aprueba.
- Licenses/NOTICE/fuente correspondiente/SBOM presentes y vinculados por versión.
- Rollback del pack conserva la versión anterior y no sobrescribe artefactos por rutas ambiguas.
- Matriz real Windows/macOS/Linux x64/ARM64 con estados `supported`, `unsupported`, `partial` y `unavailable`.
- Review de seguridad independiente y trazas de laboratorio antes de habilitar el runner.

