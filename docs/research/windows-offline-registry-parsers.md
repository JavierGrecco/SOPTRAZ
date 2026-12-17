# Evaluación de parsers de Registro Windows offline

**Estado:** investigación técnica; no hay parser de hives conectado al motor SOPTRAZ. La selección de instalación sí existe, pero todavía no se muestran build, edición ni arquitectura.

## Decisión de seguridad

No usar RegLoadAppKeyW como si garantizara inmutabilidad del hive origen. La API de Microsoft carga el hive como application hive; su documentación advierte que una ruta inexistente puede crear un hive vacío. Además, el modelo de application hive depende de los permisos concedidos y no es un parser de archivo inerte. samDesired=KEY_READ limita el handle retornado, pero no constituye por sí solo una prueba independiente de que el flujo de carga nunca produce side effects en el origen.

- [Microsoft — RegLoadAppKeyW](https://learn.microsoft.com/en-us/windows/win32/api/winreg/nf-winreg-regloadappkeyw)
- [Microsoft — Filtering registry operations on application hives](https://learn.microsoft.com/en-us/windows-hardware/drivers/kernel/filtering-registry-operations-on-application-hives)

La ruta aceptable para Field Rescue es abrir el hive como archivo de solo lectura, validar estructuras antes de seguir offsets y no aplicar transaction logs sobre el medio original. Si se decide aplicar LOG1/LOG2, la reproducción debe hacerse exclusivamente en memoria o sobre una copia aislada explícita, nunca sobre el hive de evidencia.

## Candidatos evaluados

| Proyecto | Lenguaje / licencia visible | Fortalezas | Estado para SOPTRAZ |
|---|---|---|---|
| [hivego](https://github.com/cpcf/hivego) | Go; el repositorio consultado no declara licencia ni ruta pública de importación | Parser offline read-only, sin CGO/dependencias; límites de tamaño/nodos/profundidad/valores, checksum, validación de árbol, dirty-state y fuzzing | No incorporar/vendorear hasta que el autor publique licencia y ruta estable. La ausencia de licencia no autoriza copiar código |
| [regfprobe](https://github.com/abrignoni/regfprobe) | Python 3.10+, MIT, biblioteca estándar | Lectura offline read-only; LOG1/LOG2 replay en memoria; marca hive limpio/sucio/dañado y pruebas en Windows ARM64 | Buena referencia técnica; integrar solo tras revisión de parser, corpus, permisos y coste de un runtime Python dentro de Field |
| [Regipy](https://github.com/mkorman90/regipy) | Python, MIT | Proyecto con mayor trayectoria pública, perfiles y cobertura amplia de artefactos Windows | Candidato sólido como referencia/benchmark; no se ejecuta como proceso externo mientras la puerta de supervisor siga cerrada |
| [Notatin](https://github.com/strozfriedberg/notatin) | Rust; licencia en el repositorio upstream | Parser Rust seguro, transacciones y formatos offline | Evaluar bindings/cross-compilation y contrato read-only antes de elegir |

## Alcance mínimo para R4a-2

La primera entrega no debe exportar un hive completo. Solo tiene que leer los campos allowlisted que justifican el resultado:

- SOFTWARE: ProductName, EditionID, DisplayVersion, ReleaseId, CurrentBuildNumber, UBR e InstallationType bajo Microsoft\Windows NT\CurrentVersion.
- SYSTEM: Select\Current para resolver el ControlSet00N efectivo y, si aporta una distinción útil, Control\ProductOptions\ProductType.
- La arquitectura debe quedar unknown hasta consultar un dato fiable en el hive/imagen o contrastar la arquitectura del sistema objetivo sin inferirla de la máquina WinPE que ejecuta SOPTRAZ.

No leer SAM, SECURITY, NTUSER.DAT ni perfiles de usuario en esta etapa. No exportar ProductId, claves, nombres de equipo, usuarios, rutas personales o valores arbitrarios.

## Requisitos para aceptar el parser

1. Licencia identificada y compatible; versión y checksum fijados en el repositorio.
2. Abrir el archivo con handle de solo lectura y sin seguir reparse points. Tamaño máximo explícito antes de reservar memoria.
3. Validar regf base block, checksum, hbins, límites de celdas y referencias de nodos/listas/valores antes de dereferenciar.
4. Límite de nodos, profundidad, datos por valor, memoria y tiempo. Cancelación entre etapas; no prometer cancelar una syscall bloqueada.
5. Estado clean, dirty_unreplayed, partial o corrupt en el informe. Una hive sucia sin replay no sirve para afirmar valores actuales; no ocultar ese estado.
6. Fuzzing por parser y decodificadores; corpus público de formatos Windows relevantes; comparar salidas permitidas con al menos un parser independiente.
7. Fixture sintético y captura real de laboratorio por Windows 10/11, ARM64 y x64. Las capturas reales quedan fuera del repo si contienen datos privados.
8. Test de inmutabilidad: hash del hive y LOG1/LOG2 antes/después idéntico; sin creación de archivos junto al origen.
9. El lector recibe exclusivamente Installation seleccionada y rutas derivadas internamente; nunca toma una ruta arbitraria del frontend.
10. Integración CLI y Wails consumen el mismo contrato Go. No lanzar Python/Rust/EXE externo hasta cerrar M1.5/supervisor.

## Flujo después de R4a-1

windows-offline-discovery enumera candidatos; el ID win-<sha256> deriva de Volume GUID + carpeta y la selección vuelve a inspeccionar el inventario actual. Esa selección no es identidad física ni expediente persistente. R4a-2 añade lectura de metadatos bajo los requisitos anteriores. EVTX vendrá después con parser independiente, allowlist de archivos y redacción; no mezclar ambos formatos en un recolector genérico.
