# ADR-0031 — Inspección offline de registros Windows EVTX

- **Estado:** diseño de investigación; existe un probe CLI experimental de capacidad `EvtQueryFilePath` sobre una muestra benigna explícita. El commit `30d128d` pasó CI 7/7 y Desktop 4/4 en runners estándar, pero no WinPE. El smoke condicional `SOPTRAZ_TEST_EVTX_FIXTURE` no se ejecutó porque el runner no tenía fixture. El lector offline sobre la instalación objetivo y el parser permanecen no implementados ni aprobados.
- **Fecha:** 2026-12-18
- **Ámbito:** Field Rescue / Windows Offline.
- **Relacionado:** Issue #148, ADR-0030, ADR-0023, M1.4 / Issue #5 y M1.5 / Issue #4.

## Contexto

Field Rescue necesita reconstruir evidencia previa al fallo desde una instalación Windows que no está ejecutándose. Los archivos de eventos suelen encontrarse en Windows/System32/winevt/Logs; consultar el canal System del entorno WinPE no equivale a consultar el archivo System.evtx de la instalación seleccionada.

El adaptador Windows actual de SOPTRAZ consulta canales activos System y Application con EvtQueryChannelPath. La modalidad de archivo es distinta: EvtQueryFilePath. El contrato de salida actual fue diseñado para eventos vivos del anfitrión y no debe reutilizarse sin una procedencia adicional.

## Decisión

1. **Separar los dos modos y su procedencia.** El lector vivo mantiene `host-channel`; el futuro lector offline utilizará `offline-target-file` e identificará instalación, ruta relativa allowlisted, canal, hash de captura y estado de cobertura. Nunca se mezclará evidencia de WinPE con evidencia del Windows instalado.
2. **Evaluar primero la API nativa, sin asumir que WinPE la contiene.** `EvtQueryFilePath = 0x2` consulta archivos .evt, .evtx y .etl; `EvtQueryChannelPath = 0x1` consulta canales. La disponibilidad de Wevtapi.dll, servicios y dependencias se debe detectar en runtime en WinPE x64 y ARM64. Una DLL presente no basta para declarar la API funcional. Se implementó `windows-offline-evtx-probe`, que intenta ejecutar EvtQuery/EvtNext/EvtRender/EvtClose sobre un archivo local benigno fijado por el nombre `soptraz-probe.evtx`; su éxito solo acredita esa sesión e imagen. La pasada de CI del commit `30d128d` valida los runners estándar, no la disponibilidad de Wevtapi/dependencias en WinPE. Falta ejecutarlo en WinPE x64/ARM64 reales; hasta entonces no se declara soporte de WinPE. Si no está disponible, devolver `unsupported` o utilizar un parser portable que haya superado su propia evaluación.
3. **No consultar directamente el original mediante una ruta mutable.** La API de archivo recibe una ruta, no el handle seguro que abrió SOPTRAZ. La futura adquisición debe revalidar la instalación elegida, abrir los archivos originales read-only sin seguir symlinks/junctions/reparse points, producir una copia privada de staging, verificar identidad/metadatos/hash y pasar a la API exclusivamente la copia estable. El staging debe impedir que otro proceso sustituya el archivo durante la consulta. No se permite búsqueda recursiva ni path arbitrario por defecto.
4. **Preservar siempre el original.** No habilitar, limpiar, reparar, truncar ni reescribir EVTX. No aplicar replay de logs de transacción, recuperación de chunks, carving o análisis de slack como comportamiento por defecto. Los archivos corruptos, truncados, parciales, bloqueados o inestables producen un estado parcial/no disponible con advertencias; no se arreglan para obtener resultados.
5. **Respetar la dirección de lectura.** Para .evt y .etl, usar consulta hacia adelante según la restricción documentada. No forzar reverse direction por analogía con los canales activos.
6. **Corregir y mantener la afinidad de hilo.** Un handle de consulta creado por EvtQuery debe usarse y cerrarse en el mismo hilo del sistema operativo. El adaptador vivo fija la goroutine Go con `runtime.LockOSThread` hasta cerrar el handle. Cualquier futura implementación de EvtQueryFilePath debe conservar esta regla en todo el ciclo de vida del handle.
7. **No elegir parser antes de una comparación reproducible.** Se evaluarán:
   - [omerbenamram/EVTX](https://github.com/omerbenamram/EVTX), Rust, licencia dual MIT/Apache-2.0; el manifiesto consultado declara versión 0.17.0.
   - [Velocidex/evtx](https://github.com/Velocidex/evtx), Go, Apache-2.0. La revisión del commit upstream `d29c6e8260a64a462807f0f80bdb695501f1f7d9` encontró puntos que impiden adoptarlo sin adaptación: `Chunk.Parse` puede devolver registros parciales con `nil` cuando `NewEventRecord` detecta un registro inválido; el recorrido está guiado por contadores del header y necesita límites externos explícitos; `GetChunks` puede recorrer todos los chunks del archivo, por lo que el adaptador debe imponer tamaño máximo y presupuesto de chunks. La presencia de pruebas de límites no elimina estas necesidades.
   - [0xrawsec/golang-evtx](https://github.com/0xrawsec/golang-evtx), GPL-3.0; no integrar sin resolver expresamente las obligaciones de distribución.
   Ninguno queda aprobado en esta ADR. Auditar API, licencia, procedencia, dependencias transitivas, fuzzing, errores parciales, consumo de CPU/memoria y cobertura de BinXML antes de proponer incorporación. No lanzar binarios externos; cualquier auxiliar ejecutable requiere primero los gates TUF M1.4 y supervisor M1.5.
8. **Limitar datos y salida.** Exigir allowlist de canales, providers, Event IDs y campos. Aplicar presupuestos de tamaño del archivo, chunks/registros, bytes XML, cantidad de eventos, memoria, CPU y cancelación. Descartar XML crudo, EventData, UserData, SID, nombres de usuario, rutas, argumentos y datos personales salvo que una decisión específica y justificada incorpore un campo. No inferir causalidad solo por proximidad temporal.
9. **Conservar honestidad sobre la evidencia.** Informar hash, origen, zona horaria/semántica temporal disponible, rango de registros, conteo inspeccionado, descartes, errores, truncamiento y estado final. La ausencia de un evento no prueba que nunca ocurrió: la retención puede haberlo sobrescrito o la auditoría pudo no estar habilitada.

## Prueba comparativa y puertas de aceptación

- Corpus autorizado de Windows 10/11 y Windows Server con canales representativos, archivos reales redactados y hashes conservados.
- Fixture positivo de eventos conocido y comparación contra Event Viewer / API Windows, con diferencias explicadas.
- Archivos .evt, .evtx y .etl separados; verificar restricciones de dirección de cada formato.
- EVTX limpios, vacíos, grandes, truncados, con chunks dañados, CRC/headers inválidos, BinXML desconocido, plantillas ausentes y timestamps extremos.
- Fuzzing de headers, chunks, records, templates, strings UTF-16 y decodificación BinXML; límites de tiempo, memoria y salida bajo entradas adversariales.
- Pruebas de no-follow, path traversal, junction/reparse points, sustitución concurrente, staging privado, cambios de tamaño/identidad y cancelación.
- Matriz WinPE x64 y ARM64: disponibilidad y ejecución real de Wevtapi, no solo compilación.
- Revisión de privacidad, licencia, supply chain, dependencias y compatibilidad antes de elegir parser.
- Revisión de seguridad independiente antes de usar medios de cliente.

## Consecuencias y límites

Esta ADR no implementa lectura offline de EVTX ni agrega dependencias. El probe CLI solo valida el recorrido mínimo de la API con una muestra independiente; no adquiere logs del Windows objetivo, no ofrece parser ni se incorpora a Toolbox Desktop. La muestra no está empaquetada en SOPTRAZ y la prueba real en WinPE x64/ARM64 continúa pendiente. La revisión preliminar de `Velocidex/evtx` muestra que no debe incorporarse sin endurecer el manejo de errores y añadir límites de archivo, chunks y registros; no se selecciona un parser por compatibilidad de lenguaje solamente. El siguiente paso es correr el probe en las imágenes WinPE reales y después construir fixtures/corpus autorizados para comparar parser/API, en paralelo con la validación del prototipo Registry de ADR-0030. DISM/SFC, reparación BCD, drivers, desbloqueo BitLocker, escritura de discos, ejecución de herramientas externas y recuperación de logs permanecen deshabilitados hasta cumplir sus gates específicos.
