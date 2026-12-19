# Field Offline Tool Pack v0.1 — referencias upstream fijadas

**Estado:** upstream lock, validador estático y adquisición build-only están integrados en `main`. El verificador criptográfico OpenPGP está incorporado en revisión dentro del PR #133. Este directorio todavía no contiene binarios, dependencias descargadas ni paquetes ejecutables.

## Qué fija este lock

- release exacta y tag upstream;
- asset exacto y nombre de archivo;
- URL del origen oficial;
- SHA-256 publicado;
- sistema operativo y arquitectura cuando corresponde;
- licencia escogida y requisitos de avisos/fuentes;
- clave/firma OpenPGP para el código fuente de smartmontools;
- targets publicados frente a targets que todavía requieren build.

No se usan aliases `latest`, URLs proporcionadas por usuario ni mirrors arbitrarios.

## osquery 5.24.1

Se elige explícitamente la opción Apache-2.0 de su licencia dual y se debe conservar la documentación de licencias de sus dependencias. Se fijan cinco archivos portables upstream:

| Sistema | Arquitectura | Asset | Estado |
|---|---|---|---|
| Windows | x64 | `osquery-5.24.1.windows_x86_64.zip` | Asset upstream fijado |
| Windows | ARM64 | `osquery-5.24.1.windows_arm64.zip` | Asset upstream fijado |
| Linux | x64 | `osquery-5.24.1_1.linux_x86_64.tar.gz` | Asset upstream fijado |
| Linux | ARM64 | `osquery-5.24.1_1.linux_aarch64.tar.gz` | Asset upstream fijado |
| macOS | ARM64 | `osquery-5.24.1_1.macos_arm64.tar.gz` | Asset upstream fijado |
| macOS | x64 | — | No publicado en esta release |

Las sumas se encuentran en `upstream-lock.json` y deben comprobarse contra los bytes descargados antes de extraerlos. El flujo v0.1 será standalone: sin daemon residente, extensiones, consultas libres ni conexión de red originada por el perfil.

## smartmontools 7.5

Se fija el fuente `smartmontools-7.5.tar.gz`, licencia GPL-2.0-or-later, archivo de firma `.asc`, el documento de clave pública upstream con SHA-256 y la huella OpenPGP completa:

`0C95 77FD 2C4C FCB4 B9A5 9964 0A30 812E FF3A EFF5`

La adquisición guarda el fuente, la firma y el documento de clave pública desde sus URLs fijadas, comprobando SHA-256 para los tres. El PR #133 añade `verify-smartmontools-source.mjs`: importa solo la clave fijada en un `GNUPGHOME` temporal, exige que la huella primaria coincida exactamente y valida una única firma detached y sus fingerprints, clase y expiración. No usa keyservers, dirmngr ni el keyring del usuario. **El flujo del verificador ya está implementado, pero todavía falta ejecutarlo sobre los tres bytes oficiales adquiridos realmente.** El hash por sí solo no reemplaza la firma del publicador.

El paquete de SOPTRAZ incluirá **solo `smartctl`**. Se excluyen `smartd` y `update-smart-drivedb`; no se configurarán servicios, consultas online, auto-updates ni self-tests. Para cumplir GPL, cada paquete debe incluir el código fuente correspondiente, avisos y los parches/scripts de build que se distribuyan.

Los seis builds Windows/macOS/Linux x64/ARM64 están declarados `planned`, no disponibles. El upstream indica que sus builds de CI/release pueden ser reproducibles al mantener `SOURCE_DATE_EPOCH`, recetas de build y toolchains iguales. Antes de promover un build necesitamos resolver y fijar esos tres insumos, los parches, la cadena de suministro y pruebas nativas por target.

## Cómo validar este lock

Desde la raíz del repositorio:

```sh
node scripts/toolpacks/validate-upstream-lock.mjs
node --test scripts/toolpacks/validate-upstream-lock.test.mjs
```

La validación es local y no accede a la red. Comprueba estructura, pins, orígenes, hashes declarados, plataformas, referencias de firma y exclusiones. **No descarga ni demuestra que los bytes correspondan a esos hashes, ni comprueba criptográficamente firmas OpenPGP.** Para verificar los archivos adquiridos debe utilizarse el verificador separado descrito más abajo.

## Verificar la firma OpenPGP de smartmontools

Después de adquirir los tres assets con el lock, ejecutar el verificador del PR #133 desde la raíz del repositorio:

En macOS/Linux:

```sh
gpg_path="$(command -v gpg)"
node scripts/toolpacks/verify-smartmontools-source.mjs \
  --gpg "$gpg_path" \
  --input-dir .field-toolpack-artifacts/soptraz.smartmontools \
  --json > smartmontools-source-verification.json
```

En Windows PowerShell:

```powershell
$gpgPath = (Get-Command gpg.exe).Source
node scripts/toolpacks/verify-smartmontools-source.mjs --gpg $gpgPath --input-dir .field-toolpack-artifacts/soptraz.smartmontools --json
```

#### Validación real desde GitHub Actions

Después de integrar los cambios, ejecutar manualmente **Actions → Verify smartmontools 7.5 upstream signature → Run workflow**. El workflow valida el lock, adquiere los tres archivos oficiales usando las URLs y SHA-256 fijados, ejecuta GnuPG sobre esos bytes reales y publica el JSON en el resumen de la ejecución. No guarda los assets en Git, no los extrae y no ejecuta los binarios. La ejecución manual es la evidencia pendiente; los tests con claves efímeras no la sustituyen.

El comando recibe una ruta absoluta a GnuPG. Verifica nuevamente los SHA-256 de fuente, firma y clave, crea un keyring temporal aislado, importa solo la clave fijada y exige un único resultado de firma válido con la huella primaria esperada.

**Vigencia histórica de la clave:** una clave primaria o subclave que ya venció al momento de verificar puede aceptarse únicamente si GnuPG entrega una firma criptográficamente válida (`VALIDSIG` + `EXPKEYSIG`) y las fechas de creación/vencimiento de la clave primaria y de la clave firmante demuestran que ambas estaban vigentes cuando se creó la firma. El vencimiento debe ser posterior al timestamp de la firma. Se usa `EXPKEYSIG` porque identifica el vencimiento de la clave que firmó; `KEYEXPIRED` no decide la aceptación, ya que GnuPG también puede emitirlo por subclaves vencidas no utilizadas ([formato de estados de GnuPG](https://github.com/gpg/gnupg/blob/master/doc/DETAILS)). La clave primaria y la subclave firmante se rechazan siempre si están revocadas, deshabilitadas o inválidas; el estado de subclaves que no participaron en la firma no cambia esa decisión. También se rechaza una firma con vencimiento propio ya pasado. La verificación usa la hora actual y no retrocede el reloj de GnuPG, de modo que una revocación posterior no queda oculta. El JSON informa si se aceptó un vencimiento posterior a la firma y las fechas relevantes.

El JSON informa hashes, fingerprints, fecha de firma y evidencia de vigencia; es evidencia de la estación de build, **no** una atestación firmada, metadata TUF ni autorización para ejecutar.

La suite CI cubre estados adversariales y, cuando GnuPG está disponible, crea una clave efímera y verifica una firma real sobre un fixture. Esa prueba acredita el flujo criptográfico del verificador, no que la firma de smartmontools 7.5 haya sido validada con los bytes upstream reales. Esa última comprobación continúa pendiente.

## Puertas antes de generar paquetes

1. Descargar de las URLs allowlisted; aplicar redirecciones manuales solo a HTTPS de mirrors SourceForge explícitamente permitidos; validar longitud máxima y SHA-256 del archivo final.
2. Para smartmontools, adquirir fuente/firma/clave oficiales y ejecutar `verify-smartmontools-source.mjs`; comprobar la firma con la huella primaria completa, no solo el nombre de usuario/key ID.
3. Generar SBOM, LICENSE/NOTICE y fuente correspondiente por cada pack; auditar dependencias transitivas de osquery.
4. Construir smartctl sin smartd para las seis plataformas; fijar toolchains, `SOURCE_DATE_EPOCH`, build recipes y digest de los entornos.
5. Probar binarios en Windows/macOS/Linux reales o VMs apropiadas y ejecutar los perfiles de solo lectura.
6. Publicar los Offline Tool Packs como artefactos TUF versionados; no guardar binarios de terceros en el historial Git.
7. Cerrar Issue #121 antes de habilitar uso offline después de reiniciar: el verificador actual exige `FreshBatch` para la aceptación de metadata y el lock estático no equivale a un recibo de confianza TUF.

## Fuentes upstream

- [osquery 5.24.1 release y assets](https://github.com/osquery/osquery/releases/tag/5.24.1)
- [smartmontools RELEASE_7_5](https://github.com/smartmontools/smartmontools/releases/tag/RELEASE_7_5)
- [smartmontools 7.5 source archive](https://sourceforge.net/projects/smartmontools/files/smartmontools/7.5/smartmontools-7.5.tar.gz)
- [smartmontools source signature](https://sourceforge.net/projects/smartmontools/files/smartmontools/7.5/smartmontools-7.5.tar.gz.asc)
- [smartmontools signing key document](https://github.com/smartmontools/smartmontools/blob/main/doc/old/SmartmontoolsSigningKey_2021.txt)



## Adquisición de assets upstream (solo estación de build)

La herramienta descarga solo assets elegidos del lock, desde orígenes HTTPS allowlisted. Requiere selección explícita por --asset, --tool o --all; no usa aliases latest. Las redirecciones se procesan manualmente con hosts/sufijos permitidos y máximo de saltos. Cada archivo se limita por tamaño y tiempo, se hashea durante la escritura y solo se publica si su SHA-256 coincide con el lock. La publicación usa un hard link atómico en el mismo filesystem y falla si el destino ya existe; no hay fallback que sobrescriba.

Ejemplos:

    node scripts/toolpacks/acquire-upstream-lock.mjs --asset osquery-linux-amd64 --output .field-toolpack-artifacts
    node scripts/toolpacks/acquire-upstream-lock.mjs --tool soptraz.smartmontools --output .field-toolpack-artifacts

La adquisición es una tarea de desarrollo/CI, no una función de runtime en el equipo del técnico. La selección smartmontools recoge tres inputs fijados: archivo fuente, firma detached y clave pública. Sus SHA-256 se comparan con el lock; el PR #133 incorpora un verificador OpenPGP aislado, pero todavía no se ha ejecutado sobre el source archive, la firma y la clave oficiales descargados realmente. La adquisición no extrae archivos ni ejecuta binarios, tampoco genera SBOM/NOTICE/source bundles ni crea un pack TUF importable. El recibo de adquisición registra bytes/hash, pero no es metadata firmada ni un recibo last-known-good. Issue #121 sigue bloqueando importación/uso offline después de reiniciar.
