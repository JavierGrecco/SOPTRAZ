# ADR-0026: Evaluación de postura de auditoría y recomendaciones organizacionales

- Estado: **adoptada; primera implementación read-only en curso dentro del PR #142; etapas restantes pendientes**.
- Fecha: 2026-12-11.
- Relacionadas: ADR-0010 (ciclo de intervención), ADR-0012/0013/0014 (auditoría y checkpoints), ADR-0018 (diagnóstico local), ADR-0024 (adaptadores nativos), investigación de evidencia de seguridad multiplataforma.
- Alcance: SOPTRAZ Field en Windows, macOS y Linux; futura sincronización con Hub.

## Contexto

Un técnico no siempre conoce las políticas de auditoría adecuadas para el rol de una computadora o para el riesgo de una empresa. SOPTRAZ debe poder evaluar la configuración presente, explicar las brechas y proponer un plan razonable de mejora. El objetivo no es activar indiscriminadamente todos los registros ni convertir un equipo de trabajo en un sistema de vigilancia.

Hay tres preguntas diferentes que no deben mezclarse:

1. **¿Qué está configurado ahora?** Políticas efectivas, servicios, reglas, permisos, canales, retención y capacidades disponibles.
2. **¿Qué evidencia histórica existe?** Eventos y artefactos realmente generados antes de la inspección, dentro de la ventana conservada.
3. **¿Qué convendría configurar hacia adelante?** Recomendaciones basadas en el uso, criticidad, exposición y política de la organización.

Una captura de configuración actual no demuestra que esa configuración haya estado activa en el pasado. Un evento ausente tampoco demuestra que la acción no ocurrió. Si no existía la regla, permiso o fuente de auditoría correspondiente, SOPTRAZ debe indicar que la evidencia no está disponible, no intentar reconstruirla.

## Decisión

Crear una capacidad independiente de diagnóstico llamada **Security Posture** con dos piezas:

- Un colector read-only de postura efectiva por plataforma.
- Un motor determinístico de recomendaciones organizacionales, que compara los controles observados con un perfil aprobado por la empresa.

El informe `soptraz security-posture-report` tiene una primera implementación read-only en el PR #142; la rama de trabajo incluye el adaptador nativo inicial de Windows, los cinco perfiles de rol y un primer contrato para perfiles empresariales reutilizables. No está integrado en main y continúa pendiente de validación operativa en equipos Windows representativos y revisión independiente.

El motor común no ejecuta comandos, no interpreta texto libre de logs como instrucciones y no cambia políticas. Los adaptadores nativos recogen hechos; el motor aplica reglas versionadas; la IA, cuando esté disponible, solo puede explicar hallazgos ya validados y redactar una propuesta para revisión humana.

## Perfiles de uso

Los perfiles describen el rol del equipo, no una clasificación automática del dueño:

- **Estación de trabajo estándar:** equipo individual de oficina o técnico.
- **Estación compartida / mostrador / recepción:** varias personas utilizan el mismo equipo.
- **Estación privilegiada:** administra servidores, redes, identidades o infraestructura.
- **Servidor / equipo de servicio:** presta servicios o contiene datos de negocio.
- **Equipo de alta criticidad:** maneja datos financieros, personales, comerciales, credenciales o propiedad intelectual sensible.

El perfil debe ser elegido o confirmado por un responsable. SOPTRAZ puede sugerir uno por inventario y uso, pero no debe decidirlo solo por el nombre del equipo, procesos observados o una cuenta local.

Cada organización puede declarar, con alcance explícito, sus grupos de administradores autorizados, carpetas críticas, necesidad de USB, acceso remoto, categorías de datos, política de retención y mecanismos de gestión (dominio, MDM, EDR, SIEM o Hub). No se asume que una política local prevalece sobre GPO, MDM, LDAP/AD u otras fuentes centrales.

El primer contrato reutilizable de perfil empresarial (en el PR #142, pendiente de integración y validación completa) contiene ID/nombre/versión, perfil base, contexto del negocio e intenciones por control. Su estado se etiqueta como `declared_not_verified`: describe una declaración de la empresa, no una observación del equipo. Se valida con JSON Schema embebido, JSON estricto y reglas semánticas. Las intenciones no modifican la política efectiva ni sustituyen la regla del perfil; los desacuerdos producen advertencias. Los controles de archivos, medios extraíbles, WFP y recursos compartidos requieren una referencia lógica de alcance y siguen sin sugerencias de banderas automáticas. La retención declarada es un objetivo, no una prueba de que el repositorio central conserve eventos.

## Modelo de recomendación

Cada control tendrá un identificador estable y versión, además de:

- plataforma, versión/build, edición y perfil al que aplica;
- estado observado: `configured`, `not_configured`, `partial`, `unknown`, `unsupported`, `permission_denied`, `not_applicable`;
- fuente nativa, momento de observación, cobertura y límites;
- decisión recomendada: `recommended`, `optional`, `review_required`, `not_recommended`;
- prioridad y razón concreta, sin asignar una puntuación de riesgo arbitraria;
- qué registra, qué no registra y qué pregunta de negocio responde;
- impacto esperado en volumen de eventos, almacenamiento, CPU/I/O y operación;
- exposición de datos personales o secretos y requisitos de acceso/retención;
- prerequisitos, dependencias, alcance, validación posterior y procedimiento de reversión;
- evidencia que permitirá comprobar que la política quedó activa.

El resultado nunca debe tratar `unknown` como `not_configured`, ni ausencia de eventos como cumplimiento. Una cuenta no reconocida por el usuario se presenta como **identidad pendiente de validar**, no como cuenta maliciosa. Una conexión establecida se presenta como **socket observado**, no como exfiltración.

Las reglas de recomendación son determinísticas, auditables y versionadas. Una respuesta de IA no puede cambiar la prioridad, inventar evidencia, aprobar un cambio ni ejecutar comandos.

## Recomendaciones de referencia

Los controles se activarán de forma selectiva según perfil, obligaciones, exposición y costo operativo:

### Windows

- En equipos de negocio, evaluar auditoría de inicio de sesión exitoso/fallido, cambios de cuentas/grupos, cambios de política de auditoría y limpieza del log.
- Evaluar creación de procesos (evento 4688) en estaciones privilegiadas, servidores y equipos de mayor criticidad. La captura de línea de comandos es un control separado, opt-in y con aprobación de privacidad: los argumentos pueden contener contraseñas, tokens y datos personales.
- Evaluar PnP y Audit Removable Storage cuando USB esté permitido o exista riesgo de extracción. La conexión de un dispositivo, el acceso a un objeto y la copia de un archivo son hechos diferentes.
- Auditar archivos mediante SACL solo en carpetas y objetos de negocio definidos por la empresa. No recomendar auditoría global de todos los archivos.
- Evaluar Windows Filtering Platform, Sysmon o EDR en perfiles con necesidad real de trazabilidad de procesos/red. Mostrar volumen y dependencias; no instalar ni redistribuir Sysmon de forma implícita.
- Revisar tamaño/retención del canal Security, sincronización horaria y envío a un destino separado. La evidencia local no debe ser el único respaldo frente a un administrador o atacante con control del equipo.

### macOS

- Para observación moderna de procesos/archivos, evaluar una solución instalada y administrada que tenga entitlement de Endpoint Security concedido por Apple, aprobaciones TCC/Full Disk Access y política organizacional.
- Unified Logging y Diagnostic Reports son fuentes complementarias, no un registro universal de acciones de usuario.
- BSM/audit se trata solo como fuente legacy si existen trails históricos accesibles. No se recomienda reactivarlo como estrategia nueva: está obsoleto y deshabilitado por defecto en versiones modernas.

### Linux

- En equipos que necesiten auditoría detallada, evaluar auditd con reglas específicas para autenticación, sesiones, cambios de cuentas/grupos, sudoers, archivos críticos y operaciones seleccionadas. No capturar indiscriminadamente todas las llamadas al sistema.
- Revisar persistencia y rotación del journal, permisos de lectura, estado del servicio auditd, reglas cargadas y comportamiento ante saturación/backlog.
- Usar `auid` y sesión para relacionar acciones elevadas con el usuario que inició sesión, cuando esos campos existan.

## Privacidad, minimización y retención

Las recomendaciones deben explicar qué datos personales se recogerían y quién podría leerlos. La captura de argumentos de procesos, rutas personales, nombres de usuario, IP, archivos accedidos y eventos de autenticación puede revelar información sensible.

SOPTRAZ debe:
- comenzar con minimización y mostrar una vista previa de las categorías de datos;
- no recopilar contenido de archivos, mensajes de correo, chats, contraseñas ni tokens;
- no inspeccionar el contenido de WhatsApp Web o correo para inferir transferencias;
- diferenciar evidencia local, evidencia centralizada y datos de terceros;
- ofrecer retención, acceso restringido, exportación selectiva y eliminación conforme a la política de la organización;
- dejar la decisión de vigilancia, consentimiento, información a trabajadores y cumplimiento normativo en manos de la organización y sus responsables.

La necesidad de demostrar cargas a webmail, WhatsApp u otros servicios requiere telemetría de la plataforma, DLP/EDR, proxy o registros de proveedor configurados previamente. Una conexión TLS actual no revela el contenido enviado.

## Cambios y autoridad

La primera versión será exclusivamente read-only y generará un plan explicativo. No ejecutará `auditpol /set`, `auditctl`, `launchctl`, cambios de SACL, instalación de agentes, modificación de retención ni políticas MDM/GPO.

Una etapa posterior podrá preparar intervenciones supervisadas, pero cada una exigirá:
1. configuración previa y snapshot del estado;
2. objetivo, alcance, impacto y aprobación de un responsable autorizado;
3. procedimiento reproducible, verificación y rollback;
4. registro de auditoría de la intervención;
5. prueba de que la nueva fuente genera los eventos esperados;
6. revisión de retención, acceso y volumen tras el despliegue.

La aprobación del técnico no sustituye la autorización de la empresa para cambiar una política organizacional.

## Secuencia de implementación

1. Informe read-only de postura y matriz de cobertura por perfil.
2. Adaptador Windows para consultar política efectiva de auditoría, canales y retención.
3. Informe Windows Security de autenticación, cambios de cuentas/grupos y manipulación de auditoría.
4. Cuentas, grupos y sesiones multiplataforma, con estados desconocidos explícitos.
5. USB y objetos de archivo, solo donde la auditoría preexistente permita atribución.
6. Conexiones históricas de WFP o telemetría opcional preexistente; correlación con PID + instante de creación.
7. Adaptadores Linux para auditd/journal y macOS para sesiones/logs; Endpoint Security solo como integración instalada/administrada separada.
8. Planes de cambio aprobados y, más adelante, integración de estado de flota con Hub.

## Aceptación

La capacidad no se considera lista por compilar. Debe demostrar:

- lectura efectiva frente a GPO/MDM y permisos parciales en Windows;
- cobertura por distribución e init system en Linux;
- comportamiento real por versión y permisos en macOS;
- estados correctos de `unsupported`, `unknown`, `not_configured` y `permission_denied`;
- límites de volumen, tiempo, almacenamiento y datos personales;
- pruebas de que la inspección no modifica políticas, reglas, servicios ni logs;
- validación de recomendaciones con perfiles empresariales y revisión independiente de seguridad/privacidad.

**Resultado esperado:** SOPTRAZ no solo explica qué pasó cuando hay evidencia: ayuda a una empresa a prepararse para poder investigarlo de forma lícita, proporcionada y técnicamente verificable en el futuro.
