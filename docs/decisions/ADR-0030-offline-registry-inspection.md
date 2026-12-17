# ADR-0030 — Lectura segura de metadatos del Registro Windows offline

- **Estado:** Propuesta; existe un parser Go experimental sobre snapshots sintéticos, pero la lectura nativa de hives reales y su revisión de seguridad siguen pendientes.
- **Fecha:** 2026-12-17
- **Ámbito:** Field Rescue / Windows Offline.
- **Relacionado:** Issue #148, ADR-0023, ADR-0029, M1.4 / Issue #5 y M1.5 / Issue #4.

## Contexto

La rama de trabajo ya puede enumerar volúmenes, detectar instalaciones Windows probables y volver a validar una selección por \`Volume GUID\` + carpeta \`Windows\`. También existe un validador REGF acotado que inspecciona una copia inmutable en memoria: bloque base, secuencias, checksum, hive bins, límites de celdas y celda raíz.

Existe un parser Go experimental para extraer la allowlist mínima desde una captura inmutable previamente validada como clean; todavía no abre hives reales desde un volumen. El validador estructural no obtiene build, edición, arquitectura, servicios ni configuración de arranque. Tampoco lee \`LOG\`, \`LOG1\` o \`LOG2\`, ni recupera una hive sucia.

La siguiente capacidad debe entregar solo los metadatos mínimos para identificar la instalación y orientar el diagnóstico. No debe convertirse en un lector general del Registro ni en un mecanismo para eludir controles de acceso.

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
5. No abrir hives de una instalación offline hasta revalidar la selección, validar el path del archivo y aplicar límites de tamaño/tiempo. No seguir junctions, symlinks o reparse points.
6. No leer ni exportar SAM, SECURITY, contraseñas, hashes de credenciales, secretos, SID de usuarios, perfiles ni contenido arbitrario.
7. No abrir ni reproducir archivos de transacción \`LOG\`, \`LOG1\` o \`LOG2\`. Si las secuencias no coinciden, el checksum del bloque base falla o la captura está incompleta, devolver estado no utilizable y no extraer valores.
8. No escribir, reparar, montar, desbloquear ni cambiar permisos de volúmenes.
9. La carga de cualquier binario auxiliar requiere procedencia autenticada, hash y firma verificada cuando exista, política TUF aceptada y una ruta privada no sujeta a DLL search-order hijacking. El gate M1.4 / Issue #5 sigue abierto.
10. Cualquier futura acción de mantenimiento requiere además supervisor, aprobación explícita, backup, rollback y verificación; queda fuera de esta ADR.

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

La siguiente entrega no será un lector general ni una reparación offline. Será un informe de identidad técnica mínima y cobertura de la hive seleccionada. La lectura de EVTX offline vendrá después y deberá usar un contrato de procedencia separado del registro activo del entorno WinPE.


## Estado del prototipo — 2026-12-17

- `ReadRegistryMetadataSnapshot` entrega ProductName, EditionID, DisplayVersion, CurrentBuild, UBR e InstallationType desde SOFTWARE, y Current/Default/LastKnownGood desde SYSTEM.
- Requiere que la captura pase el estado estructural `clean`; dirty, corrupta, parcial o no soportada no se consulta.
- El parser recorre HBIN y crea un índice ordenado de límites reales de celdas asignadas. Cada referencia debe resolver a uno de esos límites exactos; no basta con estar alineada ni con contener bytes que parezcan un encabezado.
- La prueba adversarial inserta una celda NK falsa dentro del payload de una celda real y confirma su rechazo.
- El informe incorpora `generated_at` UTC, tamaño/hash de la captura, estado por campo y banderas de no mutación.
- El alcance sigue siendo exclusivamente memoria: no hay apertura de hive desde volumen, validación no-follow del path, garantía de estabilidad durante captura desde disco, integración CLI/Desktop, comparación con Windows/Offreg ni pruebas con hives reales en WinPE.

La CI #1718 (7/7) y Desktop #389 (4/4) aprobaron la cabeza anterior `9d68c1e`. La actualización del prototipo/documentación genera una nueva cabeza y debe volver a validarse antes de considerar aprobado este endurecimiento.
