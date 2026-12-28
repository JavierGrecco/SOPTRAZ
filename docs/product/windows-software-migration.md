# Windows — inventario y migración de aplicaciones

**Primera entrega: inventario local de solo lectura. No es todavía un backup de aplicaciones.**

## Primera etapa

`soptraz windows-software-inventory [--json]` enumera entradas de desinstalación registradas en HKLM y HKCU, en las vistas de registro de 32 y 64 bits cuando están disponibles. Solo recoge nombre, versión, publicador, alcance y una indicación limitada del valor `WindowsInstaller`.

No utiliza `Win32_Product`, que puede iniciar comprobaciones o reconfiguraciones de Windows Installer. No lee comandos de desinstalación ni rutas, no consulta claves de producto y no copia nada. El informe queda `inventory_only`; no indica que una aplicación pueda reinstalarse.

Quedan fuera del primer adaptador: otros perfiles de usuario, inventario completo de Appx/MSIX/Microsoft Store, funciones opcionales, extensiones, aplicaciones portables y software que no registra una entrada de desinstalación. Una entrada ausente no demuestra que el equipo no tenga la aplicación.

## Clasificación para el bundle posterior

| Familia | Qué se debe preservar | Límite |
|---|---|---|
| MSI | Instalador original `.msi`, parches `.msp` requeridos, versión, arquitectura, publicador, hash, firma y parámetros documentados. | La caché `C:\Windows\Installer` no se trata como backup exportable completo. |
| EXE/bootstrapper | Archivo oficial exacto, hash, firma Authenticode, versión, arquitectura y recibo de procedencia. | `not_msi` no demuestra que el instalador sea EXE. |
| MSIX/Appx/Store | Paquete firmado, frameworks/dependencias exactas, arquitectura, publicador y requisitos/licencia. | Copiar WindowsApps no transfiere necesariamente una licencia de Store. |
| Portable | Directorio completo bajo raíz aprobada, hash de cada archivo y configuración exportada por el producto. | Puede depender de servicios, drivers, COM, registro o licencias ligadas al equipo. |
| OEM | Instaladores oficiales y versiones compatibles con el modelo. Drivers INF quedan en el bundle independiente de drivers. | Utilidades de BIOS/firmware no se ejecutan automáticamente. |

## Contrato del futuro bundle

Cada elemento migrable separará identidad, procedencia, hash/firma, licencia, dependencias, configuración exportable y restauración. No se almacenarán claves ni tokens. El manifiesto se vinculará al inventario y al catálogo autenticado TUF. Los instaladores permanecerán como assets locales fuera de Git; su ejecución seguirá bloqueada hasta cerrar M1.4, M1.5, Issue #121 y la revisión específica de cada paquete.

## Secuencia

1. Inventario Windows read-only (esta entrega).
2. Descubrimiento explícito de instaladores locales, sin rutas arbitrarias ni ejecución; comprobar tamaño, hash, firma y destino independiente.
3. Bundle versionado que una inventario, backup INF y assets verificados.
4. Adaptadores MSIX/Appx y aplicaciones portables con dependencias.
5. Restauración asistida por aplicación, aprobación individual y verificación posterior.

**Límite actual:** el comando no crea un backup, no copia archivos, no instala aplicaciones y no recupera licencias, perfiles ni datos personales.
