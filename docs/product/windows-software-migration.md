# Windows — inventario y migración de aplicaciones

**Primera etapa:** inventario del registro de aplicaciones, solo lectura.  
**Segunda etapa:** inspección de instaladores que el técnico seleccione explícitamente, solo lectura.

## Inventario instalado

`soptraz windows-software-inventory [--json]` enumera entradas de desinstalación registradas en HKLM y HKCU, en las vistas de 32 y 64 bits cuando están disponibles. Solo recoge nombre, versión, publicador, alcance y una indicación limitada del valor `WindowsInstaller`.

No utiliza `Win32_Product`, que puede iniciar comprobaciones o reconfiguraciones de Windows Installer. No lee comandos de desinstalación ni rutas, no consulta claves de producto y no copia nada. Cada fila queda `inventory_only`; no indica que una aplicación pueda reinstalarse.

## Candidatos de instaladores locales

`soptraz windows-installer-candidates --directory <carpeta-local-absoluta> [--json]` inspecciona solo el primer nivel de la carpeta elegida. Reconoce MSI, MSP, EXE, MSIX, MSIXBundle, Appx, AppxBundle, CAB, MSU y ZIP. Calcula SHA-256 de cada archivo regular, con límites por cantidad, tamaño individual y volumen total. Rechaza enlaces simbólicos, directorios, rutas UNC, unidades de red y archivos marcados como reparse/offline/cloud-recall.

El informe muestra nombre, extensión, tipo aproximado, tamaño, hash y estado de firma. No publica la ruta fuente, no recorre subcarpetas, no copia ni ejecuta instaladores y no activa descargas/hidratación de archivos cloud. En Windows, EXE/MSI/MSP/CAB usan Authenticode WinTrust V2 sin interfaz gráfica; la revocación de la cadena consulta únicamente CRL/OCSP ya presentes en caché y no intenta obtener datos de revocación por red. El archivo se mantiene abierto con acceso de lectura compartido solo para lectores mientras se calcula el hash y se verifica la firma, evitando una sustitución/escritura concurrente normal durante esa ventana. Los estados posibles separan firma confiable, resultado que demuestra ausencia de firma, fallo de confianza e indeterminación por datos de revocación no disponibles. El HRESULT `TRUST_E_NOSIGNATURE` puede representar tanto un archivo sin firma como una firma inválida. SOPTRAZ conserva el `LastError` capturado por `Proc.Call` en esa misma llamada: solo clasifica como `not_signed` cuando Windows devuelve además `TRUST_E_NOSIGNATURE`, `TRUST_E_SUBJECT_FORM_UNKNOWN` o `TRUST_E_PROVIDER_UNKNOWN`; si falta ese detalle o es distinto, falla de forma conservadora como `verification_failed`. MSIX/Appx, MSU y ZIP continúan como `unsupported` hasta implementar y probar un verificador específico de firma de paquetes. Esta etapa no extrae todavía el sujeto/huella del firmante ni lo compara con el publicador esperado. Por tanto cada candidato sigue `restore_readiness=inventory_only`, aunque Authenticode devuelva `trusted`; tampoco se revisan licencias, dependencias ni compatibilidad.

### Semántica de los estados de firma

- `trusted`: WinTrust V2 aceptó la firma y la cadena con la información de revocación disponible localmente en caché. No identifica ni confirma por sí solo que el firmante sea el publicador esperado.
- `not_signed`: solo se emite cuando `TRUST_E_NOSIGNATURE` viene acompañado por uno de los tres valores de `LastError` que Microsoft identifica como ausencia real de firma. La ausencia de ese detalle o cualquier otro valor se clasifica como `verification_failed`.
- `verification_failed`: la comprobación de firma o confianza falló; el estado no se interpreta como prueba de malware, pero el candidato no se promueve.
- `indeterminate`: no se pudo completar una decisión de confianza, por ejemplo porque faltan datos de revocación en caché. No se intenta resolverlo por red.
- `unsupported`: ese formato todavía no tiene un verificador integrado en esta etapa.

`signature_status_code` conserva el HRESULT de WinTrust y `signature_last_error_code` guarda el `LastError` capturado en la misma llamada cuando no es cero. Para `TRUST_E_NOSIGNATURE` (`0x800B0100`), solo se devuelve `not_signed` cuando `LastError` es `0x800B0100` (`TRUST_E_NOSIGNATURE`), `0x800B0003` (`TRUST_E_SUBJECT_FORM_UNKNOWN`) o `0x800B0001` (`TRUST_E_PROVIDER_UNKNOWN`); si falta el detalle o contiene otro valor, el estado es `verification_failed`. Ningún estado cambia `restore_readiness=inventory_only`; la restauración requiere además identidad del firmante, procedencia, licencia, dependencias, compatibilidad, bundle validado y aprobación del técnico.

Para diagnóstico técnico, la clasificación HRESULT actual es conservadora:

| HRESULT | Resultado | Motivo |
|---|---|---|
| `0x800B0100` | `verification_failed` | `TRUST_E_NOSIGNATURE` es ambiguo entre ausencia de firma y firma inválida. |
| `0x80092012` / `0x80092013` / `0x800B010E` | `indeterminate` | Falta comprobación/dato de revocación o el servicio de revocación no pudo responder desde la caché. |
| Otros HRESULT fallidos | `verification_failed` | Fallo de firma, cadena, política o proveedor que requiere diagnóstico. |


## Clasificación para el bundle posterior

| Familia | Qué se debe preservar | Límite |
|---|---|---|
| MSI | Instalador original `.msi`, parches `.msp` requeridos, versión, arquitectura, publicador, hash, firma y parámetros documentados. | La caché `C:\Windows\Installer` no es un backup exportable completo. |
| EXE/bootstrapper | Archivo oficial exacto, hash, firma Authenticode, versión, arquitectura y recibo de procedencia. | La extensión EXE no demuestra identidad de proveedor ni seguridad. |
| MSIX/Appx/Store | Paquete firmado, frameworks/dependencias exactas, arquitectura, publicador y requisitos/licencia. | Copiar WindowsApps no transfiere necesariamente una licencia de Store. |
| Portable | Directorio completo bajo raíz aprobada, hash de cada archivo y configuración exportada. | Puede depender de servicios, drivers, COM, registro o licencias ligadas al equipo. |
| OEM | Instaladores oficiales y versiones compatibles con el modelo. Drivers INF quedan en el bundle independiente. | Utilidades de BIOS/firmware no se ejecutan automáticamente. |

## Contrato del futuro bundle

Cada elemento migrable separará identidad, procedencia, hash/firma, licencia, dependencias, configuración exportable y restauración. No se almacenarán claves ni tokens. El manifiesto se vinculará al inventario y al catálogo autenticado TUF. Los instaladores permanecerán como assets locales fuera de Git; su ejecución seguirá bloqueada hasta cerrar M1.4, M1.5, Issue #121 y la revisión específica de cada paquete.

## Secuencia

1. Inventario Windows read-only.
2. Hash de instaladores locales seleccionados (esta entrega).
3. Validación Authenticode/MSIX, publisher y procedencia por formato.
4. Bundle versionado que una inventario, backup INF y assets verificados.
5. Adaptadores MSIX/Appx y aplicaciones portables con dependencias.
6. Restauración asistida por aplicación, aprobación individual y verificación posterior.

**Límite actual:** ninguna de estas etapas crea todavía un backup completo de programas. La segunda etapa solo genera un inventario de candidatos y hashes; no copia, instala ni restaura.
