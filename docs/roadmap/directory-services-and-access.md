# Identidades y administración de directorios — investigación y diseño

**Actualizado:** 2026-12-16  
**Seguimiento:** [Issue #145](https://github.com/JavierGrecco/SOPTRAZ/issues/145)  
**Estado:** investigado / planificado. Sin conectores ni mutaciones implementadas.

## 1. Objetivo del módulo

SOPTRAZ debe ayudar al técnico a responder preguntas operativas sobre identidades y accesos sin exigirle que domine consolas diferentes ni que escriba filtros LDAP o scripts. La experiencia debe estar organizada por tareas: no puede iniciar sesión, no accede a una carpeta, alta/baja de usuario, desbloqueo de cuenta, grupos y accesos, equipos en dominio, GPO que no aplica, confianza de equipo, privilegios y auditoría.

La idea no es copiar una consola de administración. SOPTRAZ debe traducir operaciones complejas a pasos explicados, mostrar alcance e impacto, señalar datos desconocidos y ofrecer un plan seguro antes de cambiar nada.

## 2. No existe un único Active Directory para los tres sistemas

| Plataforma / proveedor | Qué representa | Qué puede aportar SOPTRAZ |
|---|---|---|
| Microsoft AD DS on-premises | Directorio empresarial tradicional con LDAP, Kerberos, usuarios, grupos, equipos, OUs, GPO, trusts, DNS, sitios y replicación. | Inventario, salud, membresías, GPO/RSoP, DNS, sitios, delegación y help desk; escrituras separadas. |
| Microsoft Entra ID | Identidad y acceso cloud con APIs, tokens y roles propios. No es AD DS LDAP ni replica exactamente GPO. | Conector opcional OIDC/Graph, separado del proveedor AD DS, con scopes mínimos y tokens efímeros. |
| Entra Domain Services | Dominio administrado con parte de las capacidades AD DS: domain join, GPO, LDAP y Kerberos/NTLM. | Detectar dominio administrado y marcar límites de escritura sobre objetos sincronizados desde Entra. |
| Samba AD DC | Controlador de dominio compatible con numerosas operaciones AD DS; tiene utilidades propias y diferencias funcionales. | Inventario y tareas compatibles, detectando versión y límites reales; no declarar paridad total con Windows Server. |
| FreeIPA / Red Hat IdM | Identidad centralizada Linux con LDAP, Kerberos, certificados, DNS, usuarios, grupos, hosts, HBAC, sudo y RBAC. | Proveedor propio para identidad Linux; no intentar mapearlo como GPO. |
| LDAP genérico | Directorios LDAP sin semántica AD garantizada. | Navegación e inventario tipado con capacidades limitadas, sin inferir atributos AD inexistentes. |

**Distinción importante:** En Linux, realmd/adcli/SSSD sirven para descubrir, unir y consumir un dominio desde el equipo cliente; no son el servidor de directorio. En macOS, Platform SSO y Kerberos SSO integran autenticación y tickets en el cliente. Apple presenta Platform SSO como reemplazo del binding clásico; Kerberos SSO puede integrarse con AD on-prem sin que el Mac tenga que estar unido al dominio y Apple recomienda cuentas locales en muchos despliegues. Esas tecnologías de cliente no reemplazan el directorio empresarial.

## 3. Funciones que conviene aprovechar

### 3.1 Identidades y ciclo de vida

- Buscar usuarios, distinguir UPN/SAM/nombre visible y ver contenedor u OU.
- Leer estado enabled/disabled/locked, expiración, último cambio de contraseña, UPN/SAM, OU y pertenencias.
- Crear, modificar, deshabilitar y, en una fase independiente, eliminar usuarios.
- Restablecer contraseña y exigir cambio en el próximo inicio; nunca conservar ni registrar la contraseña temporal.
- Ver grupos directos y anidados, distinguir grupos de seguridad/distribución y scope.
- Comparar membresías entre snapshots y explicar de qué grupo/anidamiento procede la pertenencia.

### 3.2 Permisos y acceso efectivo

- Inventariar grupos privilegiados y anidamientos peligrosos.
- Mostrar quién puede administrar usuarios, resetear contraseñas, gestionar grupos, unir equipos o modificar GPO según ACL/delegación observable.
- Revisar pertenencias, ACLs de recurso compartido y ACLs de filesystem cuando se disponga de fuente apropiada.
- Mostrar “acceso previsto según evidencias disponibles”, nunca una conclusión universal basada solo en grupos. El resultado depende de ACLs, permisos de aplicación, tokens, restricciones de inicio de sesión, políticas y replicación.

### 3.3 Equipos, dominio y sitios

- Inventario de cuentas de equipo: habilitación, OU, sistema declarado, SPNs y señales de obsolescencia.
- Estado del canal seguro del equipo y diagnóstico de confianza.
- Resolver DC y sitio, detectar DNS SRV ausente o inconsistente y comparar conectividad.
- Diagnosticar discrepancias entre controladores y salud de replicación.
- Detectar GPO vinculadas, herencia, filtros y resultado aplicado cuando la fuente lo permita.

### 3.4 GPO y políticas

En AD DS, SOPTRAZ debería empezar con inventario/reportes de GPO, vínculos, herencia, filtros, versión, backup y RSoP. GPMC documenta modelado de políticas y resultados; el backup/restore de GPO evita recrear manualmente configuraciones.

No debe aplicar GPO ni editar SYSVOL en el primer corte. En clientes Linux no hay aplicación general de Windows GPO como la de un cliente Windows; SSSD puede consumir ciertos controles de acceso basados en GPO. En macOS la configuración empresarial se despliega por MDM/perfiles y SSO, no por una equivalencia directa de GPO.

### 3.5 Seguridad, auditoría y cuentas especiales

- Auditoría de cambios en usuarios, grupos, equipos, configuración del directorio y accesos a recursos sensibles.
- Análisis de miembros de Domain Admins, Enterprise Admins, Administrators, operadores y grupos delegados, con contexto de función.
- Políticas de contraseña por dominio y fine-grained policies cuando existan.
- Cuentas de servicio, SPN, delegación Kerberos y señales de riesgo.
- gMSA: inventario y recomendaciones de uso para evitar contraseñas estáticas cuando sea compatible.
- Windows LAPS: estado de configuración, expiración y permisos de lectura como metadatos. Las contraseñas LAPS y claves BitLocker nunca aparecen en informes ordinarios; el acceso a secretos requiere proceso separado y privilegios específicos.
- AD CS/certificados: inventario y diagnóstico de disponibilidad en fases posteriores, con análisis de plantillas y permisos separado.

**Auditoría temporal:** SOPTRAZ indicará qué subcategorías estaban habilitadas, en qué DC/host, la ventana retenida y la cobertura. No se puede reconstruir retroactivamente lo que no fue registrado o ya no se conserva.

### 3.6 Salud del protocolo

- Descubrimiento DNS SRV para LDAP/Kerberos y DC Locator.
- Verificación de certificados TLS y nombre de servidor para LDAPS/STARTTLS.
- Identificación de LDAP simple sin TLS, binds sin firma y señales de falta de channel binding.
- Eventos de auditoría LDAP y diferencias de configuración por versión Windows Server.
- Diagnóstico de hora/Kerberos, secure channel, conectividad y replicación.

SOPTRAZ no debe desactivar firma LDAP, TLS ni channel binding para resolver incompatibilidades. Debe identificar el cliente legado, documentar el impacto y proponer una ruta de migración. **No se puede inferir la postura a partir de una etiqueta “Windows Server 2025” solamente: hay que leer las políticas reales del dominio y distinguir instalación nueva de actualización.**

Según la documentación vigente de Microsoft:
- En nuevas implementaciones AD DS sobre Windows Server 2025 o posterior, la firma LDAP del lado servidor se exige por defecto; en Windows Server 2022 y anteriores, el valor predeterminado suele permitir binds firmados y no firmados.
- En nuevas implementaciones de Windows Server 2025 o posterior, LDAP channel binding parte de “When supported” y audita clientes sin CBT; en Windows Server 2022 o anteriores, el valor predeterminado descrito es “Never”, aunque las actualizaciones de seguridad de 2023 habilitaron auditoría CBT.
- Las actualizaciones in-place conservan políticas existentes en escenarios documentados, por lo que la versión instalada no determina por sí sola la configuración efectiva.
- Para diagnosticar compatibilidad, SOPTRAZ debe revisar la postura observada y los eventos de Directory Service (por ejemplo 2886–2889 para firma LDAP y 3039/3074/3075 para channel binding según versión/diagnóstico habilitado). Los eventos indican intentos/compatibilidad dentro de la cobertura retenida; no reconstruyen clientes/eventos anteriores a la auditoría.
- Firma LDAP protege integridad de sesiones SASL sin TLS, pero no da confidencialidad. Simple Bind debe protegerse con TLS (LDAPS/STARTTLS); nunca degradar cifrado ni firma para “hacer que funcione”.

## 4. Proyectos existentes y cómo aprovecharlos

### OpenRSAT

Proyecto GPL-3 multiplataforma para Windows, Linux y macOS. Sus módulos publicados cubren usuarios/equipos, DNS, Sites & Services, vista de objetos, membresías, atributos, seguridad y delegación; soporta LDAP/Kerberos y TLS. Es una referencia directa para analizar navegación, perfiles y alcance funcional desde Linux/macOS.

**Decisión:** estudiar su modelo y probarlo en laboratorio Samba/AD. No copiar ni empaquetar código/binarios en SOPTRAZ sin revisión de licencia, SBOM, seguridad, calidad, mantenimiento y compatibilidad. Su documentación pública figura como incompleta; no asumir cobertura sin probar.

### Apache Directory Studio

Navegador y editor LDAP para Windows, macOS y Linux, con editor LDIF y schema. Es útil para soporte especializado, pero expone operaciones de bajo nivel —incluidos modificar y borrar entradas— que no deben aparecer como interfaz principal para técnicos junior.

**Decisión:** usar como referencia de inspección de esquemas/atributos en laboratorio, no como interfaz embebida.

### LDAP Account Manager

Interfaz web orientada a usuarios/grupos, con funcionalidades que incluyen roles, 2FA, self-service, logging, LDAP browser y gestión de cuentas Unix. Hay diferencias entre ediciones; revisar licencia y matriz antes de decidir integración.

**Decisión:** estudiar sus flujos de ciclo de vida y delegación para inspirar asistentes más simples.

### FreeIPA / Red Hat IdM UI

Referencia para administrar usuarios, grupos, hosts, reglas HBAC, reglas sudo, RBAC, Kerberos y servicios. Proporciona el modelo de políticas que Windows GPO no representa.

**Decisión:** integrar un provider FreeIPA específico; no tratarlo como LDAP genérico.

### PingCastle

Referencia de auditoría y posture de AD. La licencia Open Source Edition es Non-Profit OSL 3.0 y su uso en servicios comerciales requiere licencia comercial específica según sus términos publicados.

**Decisión:** inspirarse en categorías de chequeo; no empaquetar ni invocar desde un servicio SOPTRAZ comercial sin aclarar licencia y permisos.

### Herramientas nativas

- Windows: ActiveDirectory PowerShell module/RSAT, ADUC, ADAC, GPMC, repadmin, dcdiag y LAPS.
- Samba: samba-tool para usuarios, grupos, GPO, DNS y tareas propias de Samba AD.
- Linux: realmd, adcli, SSSD; para FreeIPA, CLI/API/Web UI de IdM.
- macOS: Platform SSO, Kerberos SSO extension, Ticket Viewer, app-sso y MDM.

SOPTRAZ debe orquestar o complementar estas funciones con adaptadores nativos verificables, nunca asumir que todas existen en todos los SO.

## 5. Arquitectura propuesta para SOPTRAZ

### Contrato de proveedor

Un contrato común debe separar lectura, diagnósticos y acciones:

- Discover: proveedor/tenant/forest/domain, DCs, capacidades, versión y procedencia.
- Health: DNS, TLS, Kerberos/hora, conectividad, secure channel, replicación si el proveedor lo soporta.
- Inventory: users, groups, computers, OUs, hosts, hostgroups, GPO/policies y relaciones tipadas.
- AccessReview: membresías y permisos observados, con alcance y limitaciones.
- AuditCoverage: configuración, fuentes, intervalo y retención observables.
- Capabilities: operaciones concretas soportadas, requisitos, scope, reversibilidad y nivel de aprobación.

Providers separados: ad_ds, entra_id, entra_domain_services, samba_ad, freeipa y generic_ldap. No prometer paridad. Un campo no soportado debe permanecer unknown/unsupported, nunca interpretarse como sano.

### Adaptadores por sistema operativo

- Windows: primero protocolo/lectura LDAP segura y diagnósticos nativos. RSAT/ActiveDirectory PowerShell puede ser adapter opcional cuando esté instalado y autorizado.
- Linux: estado cliente mediante SSSD/realmd/adcli; directorio administrado mediante provider AD/Samba/FreeIPA.
- macOS: diagnósticos Platform SSO/Kerberos SSO, ticket state y conectividad; administrar el directorio en su provider autoritativo, no desde la cuenta local Mac.

### Bibliotecas y protocolo

go-ldap/ldap/v3 es una base Go mantenida para LDAPv3: TLS, STARTTLS, SASL, búsqueda con paginación, modify/add/delete y controles. SOPTRAZ debe envolverla con operaciones tipadas y allowlisted. La biblioteca no convierte por sí sola una operación LDAP en segura ni reemplaza validación TLS, signing, channel binding, delegación o autorización.

Entra y FreeIPA pueden requerir APIs HTTP propias, con autenticación OAuth/OIDC y tokens gestionados aparte. No forzarlos dentro de LDAP.

**Seguridad de adaptadores de comandos:** la documentación de samba-tool advierte que incluir contraseñas en argumentos/variables de entorno puede exponerlas a otros procesos y que limpiar el título del proceso ocurre después de iniciar, con una ventana de carrera. Por eso SOPTRAZ no pasará credenciales en argv, scripts, variables heredadas o archivos temporales. Si en una fase futura se usa un adapter samba-tool, debe usar un canal de credenciales efímero aprobado (por ejemplo, flujo Kerberos existente o descriptor protegido), con límites de proceso/supervisor, y nunca se implementa hasta cerrar M1.5.

## 6. Experiencia guiada para técnicos junior

Cada tarea debe mostrar el porqué y qué podría pasar:

1. Elegir tarea: desbloquear acceso o añadir a un grupo de departamento.
2. Identificar cuenta/dispositivo: resolver homónimos y dominio antes de cualquier cambio.
3. Diagnosticar: mostrar estado, grupos, políticas, evidencias y problemas de conectividad.
4. Plan y alcance: mostrar objeto exacto, DN/OU, estado actual, cambio, usuarios/equipos afectados y permisos requeridos.
5. Aprobación: permiso de técnico delegado, ticket/justificación y aprobación adicional para operaciones privilegiadas.
6. Aplicar y verificar: acción tipada, resultado posterior y auditoría de quién/cuándo/qué.
7. Recomendar: pasos siguientes y límites de evidencia.

Las acciones no reversibles (por ejemplo resetear contraseña) se etiquetan como tales. Para cambios de grupo se puede guardar la pertenencia anterior y proponer compensación, pero no prometer rollback automático ante cambios concurrentes. No habilitar borrado de objetos ni cambios globales de dominio/GPO en el primer release.

## 7. Orden de implementación

1. Perfilado del proveedor, discovery y conectividad read-only.
2. Inventario de usuarios/grupos/equipos/OUs y membresías; exportación segura.
3. Diagnóstico de login/DNS/Kerberos/LDAP/TLS y cliente SSSD/Platform SSO.
4. Auditoría de postura, delegación y privilegios con evidencia/retención.
5. Vista previa de cambios de usuario/grupo; después, acciones puntuales delegadas (unlock, reset, membership).
6. GPO, Sites/DNS/replicación, LAPS, gMSA, AD CS y Entra avanzados por provider.

Esta investigación no desplaza la secuencia P2/P3 actual. Primero cerrar pruebas nativas y aceptación de limpieza, después medición/perfiles y luego implementar el módulo de directorios de forma incremental.

## 8. Controles obligatorios antes de mutar

- Read-only por defecto.
- Autenticación integrada/Kerberos o credencial efímera; no persistir secretos de dominio/tokens.
- Validación TLS de cadena y nombre; no permitir simple bind sin TLS.
- Paginación y límites; timeouts/cancelación; control de referrals y no seguirlos a otros bosques/DC sin aprobación.
- Delegación granular por OU/acción; evitar Domain Admin.
- Preflight, plan visible, ticket/justificación, aprobación, auditoría y verificación post-acción.
- Doble aprobación para grupos privilegiados, cambios masivos, trusts, GPO, ACLs, DC/FSMO, schema, replicación o políticas LDAP.
- Secretos LAPS/BitLocker, contraseñas, hashes, tokens y atributos confidenciales fuera de informes, logs, crash dumps y contexto IA.
- Tests con laboratorios desechables; ninguna prueba de escritura contra dominios productivos.

## 9. Referencias técnicas consultadas

### Microsoft
- [ActiveDirectory PowerShell module](https://learn.microsoft.com/en-us/powershell/module/activedirectory/)
- [Comparar AD DS, Entra ID y Entra Domain Services](https://learn.microsoft.com/en-us/entra/identity/domain-services/compare-identity-solutions)
- [Entra Domain Services overview](https://learn.microsoft.com/en-us/entra/identity/domain-services/overview)
- [Delegación de control AD DS](https://learn.microsoft.com/en-us/windows-server/identity/ad-ds/manage/delegation-control-wizard)
- [GPMC](https://learn.microsoft.com/en-us/windows-server/identity/ad-ds/manage/group-policy/group-policy-management-console)
- [Backup/restore GPO](https://learn.microsoft.com/en-us/windows-server/identity/ad-ds/manage/group-policy/group-policy-backup-restore)
- [Windows LAPS](https://learn.microsoft.com/en-us/windows-server/identity/laps/laps-technical-reference)
- [Auditoría avanzada](https://learn.microsoft.com/en-us/windows-server/identity/ad-ds/plan/security-best-practices/advanced-audit-policy-configuration)
- [LDAP signing](https://learn.microsoft.com/en-us/windows-server/identity/ad-ds/ldap-signing) — nuevos AD DS Windows Server 2025 y posteriores exigen firma LDAP por defecto; dominios anteriores y actualizaciones deben evaluarse según políticas efectivas.
- [LDAP channel binding](https://learn.microsoft.com/en-us/windows-server/identity/ad-ds/ldap-channel-binding) — valores y auditoría CBT varían por versión y tipo de implementación.
- [LDAP signing por Group Policy](https://learn.microsoft.com/en-us/windows-server/identity/manage-ldap-signing-group-policy)
- [Replicación AD DS](https://learn.microsoft.com/en-us/windows-server/identity/ad-ds/manage/troubleshoot/Troubleshooting-Active-Directory-Replication-Problems)

### Samba, Linux y macOS
- [Samba AD DC (Ubuntu)](https://ubuntu.com/server/docs/how-to/samba/provision-samba-ad-controller/)
- [samba-tool manual](https://www.samba.org/samba/docs/current/man-html/samba-tool.8.html) — documenta explícitamente el riesgo de pasar contraseñas por argumentos, variables o ficheros de credenciales.
- [FreeIPA documentation](https://www.freeipa.org/page/Documentation)
- [Red Hat IdM — usuarios, grupos, hosts y controles](https://docs.redhat.com/en/documentation/red_hat_enterprise_linux/9/html/managing_idm_users_groups_hosts_and_access_control_rules/)
- [SSSD — AD provider y realmd](https://sssd.io/docs/ad/ad-provider.html)
- [Apple Platform SSO](https://developer.apple.com/documentation/authenticationservices/platform-single-sign-on-sso)
- [Apple Kerberos SSO extension](https://support.apple.com/guide/deployment/kerberos-sso-extension-depe6a1cda64/web)

### Proyectos
- [OpenRSAT](https://github.com/tranquilit/OpenRSAT)
- [Apache Directory Studio](https://directory.apache.org/studio/)
- [LDAP Account Manager feature matrix](https://www.ldap-account-manager.org/lamcms/featureMatrix)
- [PingCastle licensing/download](https://pingcastle.com/download/)
- [go-ldap/ldap](https://github.com/go-ldap/ldap)
