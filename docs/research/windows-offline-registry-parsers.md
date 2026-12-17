# Evaluación de parsers de Registro Windows offline

**Estado:** se añadió un validador estructural REGF puro sobre una copia en memoria; aún no hay parser de claves/valores conectado ni se muestran build, edición o arquitectura. La selección de instalación ya existe.

## Decisión de seguridad

No usar RegLoadAppKeyW como si garantizara inmutabilidad del hive origen. La API de Microsoft carga el hive como application hive; su documentación advierte que una ruta inexistente puede crear un hive vacío. Además, el modelo de application hive depende de los permisos concedidos y no es un parser de archivo inerte. samDesired=KEY_READ limita el handle retornado, pero no constituye por sí solo una prueba independiente de que el flujo de carga nunca produce side effects en el origen.

- [Microsoft — RegLoadAppKeyW](https://learn.microsoft.com/en-us/windows/win32/api/winreg/nf-winreg-regloadappkeyw)
- [Microsoft — Filtering registry operations on application hives](https://learn.microsoft.com/en-us/windows-hardware/drivers/kernel/filtering-registry-operations-on-application-hives)

La ruta aceptable para Field Rescue es abrir el hive como archivo de solo lectura, tomar una copia acotada e inmutable en memoria, validar el bloque base y el grafo de bins/celdas antes de consultar claves y nunca aplicar transaction logs sobre el medio original. Si se decide aplicar LOG1/LOG2, la reproducción debe hacerse exclusivamente en memoria o sobre una copia aislada explícita, nunca sobre el hive de evidencia.

### Primera puerta ya implementada

`internal/modules/windowsoffline/registryhive_snapshot.go` expone `CaptureRegistryHiveSnapshot(io.ReaderAt, size)`. Rechaza tamaños fuera del rango 4 KiB–256 MiB antes de leer, copia exactamente el rango con `io.ReadFull`, rechaza short reads, mantiene el buffer en un campo privado y calcula SHA-256. La copia es independiente del origen después de completarse, pero el helper no puede demostrar que el origen no cambió durante la lectura; esa garantía le corresponde al futuro adaptador WinPE mediante handle y comprobaciones pre/post. El helper no abre archivos del sistema.

`internal/modules/windowsoffline/registryhive.go` expone `InspectRegistryHiveSnapshot([]byte)`. Sobre bytes que ya estén en memoria valida:
- firma `regf`, versión primaria y tipo/formato;
- XOR del bloque base (508 bytes), secuencias primaria/secundaria y tamaño declarado;
- cadena de `hbin` contigua, tamaño y alineación de cada bin;
- cobertura de celdas asignadas/libres, tamaño y alineación de cada celda;
- que el root cell señalado exista, esté asignado y contenga un nodo `nk` con nombre dentro de su celda.

Clasifica `clean`, `dirty_unreplayed`, `partial`, `corrupt` o `unsupported`. Una discrepancia de secuencias o checksum queda bloqueada como `dirty_unreplayed`; no se consultan valores. Alcanzar el máximo de bins/celdas o declarar un rango por encima del tamaño soportado es `unsupported`, no `corrupt`: la inspección se detuvo por política y no demuestra que la hive esté dañada. El validador no abre archivos ni sabe de rutas: su contrato es bytes ya copiados a una captura acotada. El XOR no es un hash criptográfico y la validación de estructura no prueba que todas las referencias/valores del hive sean semánticamente correctos.



La matriz exacta `77e2420` aprobó CI general **7/7** y Desktop **4/4**. La implementación es un primer bloque de seguridad, no un lector offline terminado.

### Hallazgos de TREX que impiden declararlo aceptado

Se revisó el código en el commit exacto asociado a `v0.0.0-20261211070427-6b527388eb11`:
- `OpenSnapshot` crea una copia en memoria antes de indexar; `VerifiedSHA256` solo anuncia el digest del snapshot propio.
- `Open` comprueba la firma `regf` y la versión mayor/menor, pero no contrasta el checksum XOR del bloque base ni si las secuencias primaria/secundaria coinciden.
- No se encontró replay de `.LOG`, `.LOG1` ni `.LOG2` en ese paquete.
- El test del paquete contiene un hive sintético, un test de short reads/versiones y un fuzz de celdas con entrada limitada; no acredita una colección de hives reales Windows 10/11.
- El módulo completo declara dependencias ajenas al paquete registry y requiere Go 1.25.5. Aunque el parser directo tiene superficie pequeña, falta medir el coste real del grafo y la distribución offline de módulos.

Conclusión: el validador propio es la primera puerta, no el parser. TREX queda como candidato para spike con capturas reales, pero no se agrega a `go.mod` ni se publican valores de Registro hasta cerrar estas faltas.


## Candidatos evaluados

| Proyecto | Lenguaje / licencia visible | Fortalezas | Estado para SOPTRAZ |
|---|---|---|---|
| [hivego](https://github.com/cpcf/hivego) | Go; el repositorio consultado no declara licencia ni ruta pública de importación | Parser offline read-only, sin CGO/dependencias; límites de tamaño/nodos/profundidad/valores, checksum, validación de árbol, dirty-state y fuzzing | No incorporar/vendorear hasta que el autor publique licencia y ruta estable. La ausencia de licencia no autoriza copiar código |
| [regfprobe](https://github.com/abrignoni/regfprobe) | Python 3.10+, MIT, biblioteca estándar | Lectura offline read-only; LOG1/LOG2 replay en memoria; marca hive limpio/sucio/dañado y pruebas en Windows ARM64 | Buena referencia técnica; integrar solo tras revisión de parser, corpus, permisos y coste de un runtime Python dentro de Field |
| [Regipy](https://github.com/mkorman90/regipy) | Python, MIT | Proyecto con mayor trayectoria pública, perfiles y cobertura amplia de artefactos Windows | Candidato sólido como referencia/benchmark; no se ejecuta como proceso externo mientras la puerta de supervisor siga cerrada |
| [Notatin](https://github.com/strozfriedberg/notatin) | Rust; licencia en el repositorio upstream | Parser Rust seguro, transacciones y formatos offline | Evaluar bindings/cross-compilation y contrato read-only antes de elegir |
| [TREX registry](https://github.com/tinyrange/trex/tree/main/windows/registry) | Go, Apache-2.0; pseudo-versión publicada 2026-12-11 | API `OpenSnapshot` copia los bytes a memoria inmutable, `VerifiedSHA256`, lector portable y límites en celdas/índices; permite integrarlo sin cargar el hive en el Registro de Windows | Mejor candidato Go para un spike aislado, pero no aceptado aún: `Open` valida firma/versión, no checksum XOR ni secuencias; sin replay LOG1/LOG2 y sin fixture real público en su test del paquete. Baja adopción (tres estrellas/una referencia importadora visibles al revisar). La licencia es clara, no la madurez |
| [Manticore REGF](https://github.com/TheManticoreProject/Manticore) | Go, MIT; versión etiquetada v1.1.9 | API de lectura de hive y soporte de transacciones | No conectar directamente: el objeto `Hive` también expone métodos de mutación `CreateKey`, `DeleteKey`, `DeleteValue` y `Save`. Requeriría un wrapper que impida esas rutas y pruebas adicionales |


## Alcance mínimo para R4a-2

La primera entrega no debe exportar un hive completo. Solo tiene que leer los campos allowlisted que justifican el resultado:

- SOFTWARE: ProductName, EditionID, DisplayVersion, ReleaseId, CurrentBuildNumber, UBR e InstallationType bajo Microsoft\Windows NT\CurrentVersion.
- SYSTEM: Select\Current para resolver el ControlSet00N efectivo y, si aporta una distinción útil, Control\ProductOptions\ProductType.
- La arquitectura debe quedar unknown hasta consultar un dato fiable en el hive/imagen o contrastar la arquitectura del sistema objetivo sin inferirla de la máquina WinPE que ejecuta SOPTRAZ.

No leer SAM, SECURITY, NTUSER.DAT ni perfiles de usuario en esta etapa. No exportar ProductId, claves, nombres de equipo, usuarios, rutas personales o valores arbitrarios.

## Requisitos para aceptar el parser

1. Licencia identificada y compatible; versión y checksum fijados en el repositorio.
2. Abrir el archivo con handle de solo lectura y sin seguir reparse points. Tamaño máximo explícito antes de reservar memoria; comparar el tamaño y el hash del origen antes/después de la captura.
3. Validar regf base block, checksum, secuencias, hbins y límites de celdas. Luego el parser debe validar referencias de nodos/listas/valores antes de dereferenciar.
4. Límite de nodos, profundidad, datos por valor, memoria y tiempo. Cancelación entre etapas; no prometer cancelar una syscall bloqueada.
5. Estado clean, dirty_unreplayed, partial o corrupt en el informe. Una hive sucia sin replay no sirve para afirmar valores actuales; no ocultar ese estado.
6. Fuzzing por parser y decodificadores; corpus público de formatos Windows relevantes; comparar salidas permitidas con al menos un parser independiente.
7. Fixture sintético y captura real de laboratorio por Windows 10/11, ARM64 y x64. Las capturas reales quedan fuera del repo si contienen datos privados.
8. Test de inmutabilidad: hash del hive y LOG1/LOG2 antes/después idéntico; sin creación de archivos junto al origen.
9. El lector recibe exclusivamente Installation seleccionada y rutas derivadas internamente; nunca toma una ruta arbitraria del frontend.
10. Integración CLI y Wails consumen el mismo contrato Go. No lanzar Python/Rust/EXE externo hasta cerrar M1.5/supervisor.

## Flujo después de R4a-1

windows-offline-discovery enumera candidatos; el ID win-<sha256> deriva de Volume GUID + carpeta y la selección vuelve a inspeccionar el inventario actual. Esa selección no es identidad física ni expediente persistente. R4a-2 añade lectura de metadatos bajo los requisitos anteriores. EVTX vendrá después con parser independiente, allowlist de archivos y redacción; no mezclar ambos formatos en un recolector genérico.
