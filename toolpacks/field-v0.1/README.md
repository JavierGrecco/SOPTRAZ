# Field Offline Tool Pack v0.1 — referencias upstream fijadas

**Estado:** upstream lock y validador estático integrados en main; pipeline de adquisición disponible solo para estaciones de build. Este directorio todavía no contiene binarios, dependencias descargadas ni paquetes ejecutables.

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

La adquisición guarda el fuente, la firma y el documento de clave pública desde sus URLs fijadas, comprobando SHA-256 para los tres. La siguiente etapa debe importar esa clave en un keyring aislado, comprobar que la huella primaria coincide exactamente y validar la firma del archivo fuente. El hash por sí solo no reemplaza la firma del publicador.

El paquete de SOPTRAZ incluirá **solo `smartctl`**. Se excluyen `smartd` y `update-smart-drivedb`; no se configurarán servicios, consultas online, auto-updates ni self-tests. Para cumplir GPL, cada paquete debe incluir el código fuente correspondiente, avisos y los parches/scripts de build que se distribuyan.

Los seis builds Windows/macOS/Linux x64/ARM64 están declarados `planned`, no disponibles. El upstream indica que sus builds de CI/release pueden ser reproducibles al mantener `SOURCE_DATE_EPOCH`, recetas de build y toolchains iguales. Antes de promover un build necesitamos resolver y fijar esos tres insumos, los parches, la cadena de suministro y pruebas nativas por target.

## Cómo validar este lock

Desde la raíz del repositorio:

```sh
node scripts/toolpacks/validate-upstream-lock.mjs
node --test scripts/toolpacks/validate-upstream-lock.test.mjs
```

La validación es local y no accede a la red. Comprueba estructura, pins, orígenes, hashes declarados, plataformas, referencias de firma y exclusiones. **No descarga ni demuestra que los bytes correspondan a esos hashes, y tampoco comprueba criptográficamente firmas OpenPGP**.

## Puertas antes de generar paquetes

1. Descargar de las URLs allowlisted; aplicar redirecciones manuales solo a HTTPS de mirrors SourceForge explícitamente permitidos; validar longitud máxima y SHA-256 del archivo final.
2. Para smartmontools, comprobar firma OpenPGP con la huella completa, no solo el nombre de usuario/key ID.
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

La adquisición es una tarea de desarrollo/CI, no una función de runtime en el equipo del técnico. La selección smartmontools recoge tres inputs fijados: archivo fuente, firma detached y clave pública. Sus SHA-256 se comparan con el lock; **la comprobación criptográfica OpenPGP sigue pendiente**. No extrae archivos, no ejecuta binarios, no genera SBOM/NOTICE/source bundles ni crea un pack TUF importable. El recibo JSON registra bytes/hash, pero no es metadata firmada ni un recibo last-known-good. Issue #121 sigue bloqueando importación/uso offline después de reiniciar.
