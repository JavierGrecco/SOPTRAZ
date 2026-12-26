# ADR-0030 — Lectura segura de metadatos del Registro Windows offline

- **Estado:** Prototipo read-only funcional en la rama #142; decisión provisional, no habilitada para producción. CI 7/7 y Desktop 4/4 aprobaron la cabeza 1e16a19; faltan hives reales/WinPE y revisión independiente.
- **Fecha:** 2026-12-17
- **Ámbito:** Field Rescue / Windows Offline.
- **Relacionado:** Issue #148, ADR-0023, ADR-0029, M1.4 / Issue #5 y M1.5 / Issue #4.

## Contexto

La rama de trabajo enumera volúmenes, detecta instalaciones Windows probables y revalida una selección por `Volume GUID` + carpeta `Windows`. También contiene un validador REGF y un parser acotado que extrae metadatos desde capturas inmutables.

La adquisición Windows está conectada: abre la raíz del volumen y los componentes `Windows/System32/Config` como nombres relativos a handles padre mediante `NtCreateFile`, `RootDirectory` y `OBJ_DONT_REPARSE`. Rechaza reparse points y no usa fallback basado en rutas concatenadas. La hive se abre sin compartir escritura/borrado, se copia en bloques cancelables de 1 MiB, con límite de 256 MiB, y se compara identidad/tamaño/tiempos antes y después.

El bundle y las entradas CLI/Toolbox exponen seis campos de SOFTWARE y tres de SYSTEM, sin API genérica del Registro. El validador estructural no acredita autenticidad ni integridad semántica completa; no lee `LOG`, `LOG1` o `LOG2`, ni recupera una hive sucia. CI y Desktop prueban el código y fixtures automatizados, no sustituyen el laboratorio WinRE/WinPE ni la comparación independiente con Windows/Offreg.

## Alternativas evaluadas

### 1. \`RegLoadAppKey\`

Se descarta como primera ruta. Microsoft documenta que carga la hive como application hive y entrega un handle para operar sobre ella. La documentación también indica que una aplicación que carga correctamente una application hive puede modificarla y que la seguridad se basa en el descriptor del archivo. Limitar los accesos solicitados en el wrapper no elimina la capacidad de escritura expuesta por el modelo de API ni resuelve la preocupación de recuperación/replay que todavía no está probada para nuestro escenario.

No se utilizará como fallback silencioso.

### 2. Windows Offline Registry Library (\`Offreg.dll\`)

Es el candidato nativo para una prueba controlada. \`OROpenHive\` carga la hive en memoria y la valida; requiere acceso de lectura al archivo y la documentación indica que no intenta repararla cuando la validación falla. \`ORGetValue\` permite obtener valores concretos y \`ORCloseHive\` libera la memoria. La librería también expone funciones que crean, eliminan, cambian y guardan datos; por tanto, no es correcto describirla como una API intrínsecamente read-only.

La documentación advierte que la biblioteca no aplica las comprobaciones de acceso por objeto que se realizan al cargar una hive al Registro activo. Su uso no puede convertirse en una vía para eludir permisos. Además, la documentación pública consultada indica que \`Offreg.dll\` se proporciona mediante el WDK y que debe enlazarse dinámicamente; no confirma que venga en todas las imágenes Windows/WinPE actuales ni ofrece evidencia suficiente de disponibilidad uniforme x64/ARM64 para nuestro medio.

**Conclusión:** candidata para laboratorio y comparación; no se incorpora ni se carga desde el producto hasta verificar distribución, firma/procedencia, compatibilidad y límites de seguridad.

### 3. Parser propio Go, limitado a un contrato de metadatos

Se mantiene como alternativa de producto. Evita cargar una DLL nativa externa, permite límites de memoria/CPU propios y fuzzing integrado; también implica implementar y auditar correctamente la navegación de celdas, índices de subclaves, datos inline/externos y referencias malformadas.

El parser experimental ya existe y cuenta con límites explícitos y pruebas sintéticas adversariales, incluida la comprobación de que un offset alineado dentro del payload de otra celda no se acepte como límite de celda. Esto no satisface todavía los criterios de habilitación: faltan fixtures reales de Windows, comparación independiente, apertura segura desde archivo y ensayos WinPE.

## Decisión provisional

1. Mantener R4a-2 como validador estructural únicamente. \`clean\` significa que pasó las comprobaciones estructurales implementadas; no acredita integridad semántica completa, autenticidad ni ausencia de manipulación.
2. No usar \`RegLoadAppKey\` como ruta de producto ni como fallback.
3. Ejecutar una prueba comparativa de \`Offreg.dll\` en Windows de laboratorio. No copiar ni empaquetar la DLL dentro del repositorio ni cargar una copia no verificada.
4. Mantener el parser Go actual como prototipo experimental, con interfaz estrecha y solo valores allowlisted. Comparar sus resultados con Offreg y herramientas oficiales de Windows en fixtures reales/controlados antes de declararlo apto para producción.
5. Abrir hives solo después de revalidar la selección. En Windows, usar `NtCreateFile` con `RootDirectory` y `OBJ_DONT_REPARSE` para cada componente relativo, comprobar atributos desde el handle y no usar fallback basado en rutas. Abrir el archivo sin compartir escritura/borrado, limitar la captura a 256 MiB, copiar en bloques cancelables y comparar identidad/tamaño/fechas antes/después. Si el no-follow no está disponible, fallar cerrado.
6. No leer ni exportar SAM, SECURITY, contraseñas, hashes de credenciales, secretos, SID de usuarios, perfiles ni contenido arbitrario.
7. No abrir ni reproducir archivos de transacción \`LOG\`, \`LOG1\` o \`LOG2\`. Si las secuencias no coinciden, el checksum del bloque base falla o la captura está incompleta, devolver estado no utilizable y no extraer valores.
8. No escribir, reparar, montar, desbloquear ni cambiar permisos de volúmenes.
9. La carga de cualquier binario auxiliar requiere procedencia autenticada, hash y firma verificada cuando exista, política TUF aceptada y una ruta privada no sujeta a DLL search-order hijacking. El gate M1.4 / Issue #5 sigue abierto.
10. Cualquier futura acción de mantenimiento requiere además supervisor, aprobación explícita, backup, rollback y verificación; queda fuera de esta ADR.
11. Después de extraer el informe allowlisted, el consumidor debe llamar `RegistryHiveSnapshot.Close()`, que limpia el buffer privado y el digest en memoria. Este control de ciclo de vida no constituye garantía de borrado forense de todas las copias que pudiera conservar el runtime.

## Allowlist inicial propuesta

- **SOFTWARE** \`Microsoft\\Windows NT\\CurrentVersion\`: \`ProductName\`, \`EditionID\`, \`DisplayVersion\`, \`CurrentBuild\`, \`UBR\`, \`InstallationType\`.
- **SYSTEM** \`Select\`: \`Current\`, \`Default\`, \`LastKnownGood\`.

Se aceptarán solo tipos y tamaños esperados (por ejemplo, \`REG_SZ\` acotado para cadenas y \`REG_DWORD\` para enteros). Se normalizarán los datos; no se devolverán bytes crudos, ni valores no incluidos en la allowlist. No se consultará \`ProductId\`, claves de cuentas ni rutas de perfiles.

La falta de un valor no se interpretará como falso, cero o configuración por defecto. Cada campo debe informar \`present\`, \`missing\`, \`invalid_type\`, \`invalid_data\`, \`unavailable\` o \`not_read\`.

## Puertas de aceptación

- Fixtures reales de SYSTEM/SOFTWARE de Windows soportados, con datos redactados y permiso para usarlos.
- Parser fuzzed y con límites para hive malformada, índices cíclicos, offsets interiores, celdas libres, datos externos, nombres UTF-16 inválidos y longitudes extremas.
- Comparación de resultados contra Windows/Offreg en un corpus controlado.
- Matriz WinPE x64 y ARM64; DLL ausente o incompatible debe quedar \`unsupported\`, nunca como inventario vacío.
- Pruebas de path traversal, reparse points, junctions, cambios concurrentes y archivos mayores al presupuesto.
- Verificación de que la salida no contiene valores fuera de la allowlist.
- CI verde en las plataformas declaradas y prueba de laboratorio WinPE con hardware real.
- Revisión de seguridad independiente antes de habilitar uso en medios de cliente.

## Consecuencias

La siguiente entrega de Field Rescue debe validar este prototipo con hives reales autorizadas y WinRE/WinPE de laboratorio. La lectura de EVTX offline vendrá después y deberá usar un contrato de procedencia separado del registro activo del entorno WinPE.


## Estado de implementación experimental — 2026-12-17

- `ReadRegistryMetadataSnapshot` entrega ProductName, EditionID, DisplayVersion, CurrentBuild, UBR e InstallationType desde SOFTWARE, y Current/Default/LastKnownGood desde SYSTEM.
- Requiere estructura REGF `clean`; dirty, corrupta, parcial o no soportada no se consulta. No se reproducen LOG/LOG1/LOG2.
- Cada hive conserva estado, hash y advertencias independientes; si una falla, la otra puede seguir disponible y el resultado global será parcial.
- Los consumidores limpian la copia binaria y el digest de cada hive mediante `Close()` inmediatamente después del parseo; el informe conserva solo campos allowlisted y el SHA-256.
- CLI: `soptraz windows-offline-metadata --select ID [--json]`. Toolbox Desktop ofrece la misma operación luego de descubrir y revalidar la selección. La interfaz solo muestra los nueve campos allowlisted y declara explícitamente que no hay mutaciones/escrituras/herramientas.
- Windows CI prueba en directorios temporales apertura relativa, traversal, rechazo de reparse point cuando el runner permite crear symlinks y denegación de escritores concurrentes. Esto no equivale a leer hives reales en volúmenes de clientes ni a probar WinPE.
- La cabeza `1e16a19` aprobó CI #1727 (7/7) y Desktop #398 (4/4), incluyendo Windows, Ubuntu, macOS ARM/Intel, race detector, fuzzing e higiene.
- Pendiente para producción: fixtures reales autorizadas, comparación independiente Windows/Offreg, ensayos WinRE/WinPE x64/ARM64, matriz ACL/NTFS/ReFS/BitLocker desbloqueado y revisión independiente de seguridad.
