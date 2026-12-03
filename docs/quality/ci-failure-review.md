# Revisión de fallos de GitHub Actions

**Revisión:** 2026-11-27  
**Repositorio:** `JavierGrecco/SOPTRAZ`  
**Rama auditada:** `main`  
**Alcance:** 65 ejecuciones de Actions disponibles al 27 de noviembre de 2026, hasta el commit `079d240`.

## Resultado ejecutivo

Se revisaron 65 ejecuciones: **60 pushes del CI principal en main (24 fallidos y 36 exitosos), 1 PR de Dependabot exitoso y 4 ejecuciones dinámicas de Dependabot exitosas; no hubo cancelaciones**. Los runs #52–#54 comparten una regresión de construcción de `artifact.go`; #55 fue formato del fixture; #59 fue formato de una tabla de casos de CLI. Los runs #60 y #61 pasaron Windows, macOS, Ubuntu, Race Detector y fuzzing.

La revisión no atribuye cada job rojo a una causa distinta. Cuando tres runners fallan en el mismo paso con el mismo mensaje, se cuenta como una sola causa reproducida en tres plataformas.

## Inventario de ejecuciones fallidas

| Run | Commit | Job(s) que fallaron | Causa observada | Diagnóstico |
|---|---|---|---|---|
| [#1](https://github.com/JavierGrecco/SOPTRAZ/actions/runs/46057622504) | `7a21dd5` | Formato en Windows, macOS y Ubuntu | `internal/app/cli/cli.go` e `internal/platform/host/info.go` no estaban formateados | Defecto inicial de formato, no de lógica. Corregido con `gofmt` en `f1d4254`. Race Detector había pasado. |
| [#3](https://github.com/JavierGrecco/SOPTRAZ/actions/runs/46058756261) | `065b785` | `go vet` en las tres plataformas y Race Detector | `go: updates to go.mod needed; go mod tidy` | El módulo principal declaraba JSON Schema, pero no expresaba el requisito indirecto `golang.org/x/text v0.14.0` que exige el grafo del validador. Corregido en `8fb8f5f`. |
| [#6](https://github.com/JavierGrecco/SOPTRAZ/actions/runs/46060274551) | `13203ed` | Formato/compilación en los tres sistemas y Race Detector | Los delimitadores de strings JSON quedaron escapados de forma inválida; el Race Detector también informó falta del checksum de `modernc.org/sqlite v1.63.0` | Dos defectos distintos: fixture Go mal generado y `go.sum` sin las dos entradas del módulo SQLite. |
| [#7](https://github.com/JavierGrecco/SOPTRAZ/actions/runs/46060401041) | `8eda81c` | Formato/compilación y Race Detector | Persistían escapes incorrectos en los tests agregados; seguía sin estar completo el conjunto de checksums del driver SQLite | Repetición del defecto de fuente y de dependencias, no una regresión de la cadena de auditoría. |
| [#8](https://github.com/JavierGrecco/SOPTRAZ/actions/runs/46060504326) | `ca50a1e` | Formato en los tres sistemas y Race Detector | El test de concurrencia contenía escapes sobrantes dentro de `fmt.Sprintf`; Race Detector seguía reclamando el checksum del driver | Repetición de los dos defectos previos. |
| [#9](https://github.com/JavierGrecco/SOPTRAZ/actions/runs/46060840889) | `3dfe5de` | Formato en los tres sistemas | `gofmt` señaló tres archivos: constantes alineadas, concatenación de SQL y una línea en blanco | La dependencia ya podía ejecutar el Race Detector; quedaba normalizar formato. Se añadió además el diagnóstico `gofmt -d` a CI. |
| [#10](https://github.com/JavierGrecco/SOPTRAZ/actions/runs/46061012394) | `128db29` | `go test` en Windows | `invalid uri authority: C:` al abrir SQLite | Defecto funcional multiplataforma: `file://C:/...` colocaba la letra de unidad en la autoridad URI. Linux, macOS y Race Detector pasaron. |
| [#11](https://github.com/JavierGrecco/SOPTRAZ/actions/runs/46061291236) | `1d33234` | Formato en los tres sistemas | El nuevo test tenía imports fuera del orden de `gofmt` | Defecto de formato posterior al arreglo de URI. Race Detector pasó. Se ordenaron imports en `ccc07a7`. |

La ejecución posterior al arreglo de imports es [#12](https://github.com/JavierGrecco/SOPTRAZ/actions/runs/46061389071), commit `ccc07a7`: los cuatro jobs terminaron correctamente.

| [#13](https://github.com/JavierGrecco/SOPTRAZ/actions/runs/46062376162) | `9cc3976` | Módulos en Ubuntu; `go vet` Windows/macOS; Race Detector | `go mod tidy -diff` quitó `github.com/google/pprof` y `modernc.org/fileutil` del `go.mod`; el helper de rutas no tenía imports para `runtime` y `strings` | El manifiesto incluía dos requisitos indirectos redundantes que pertenecen al grafo transitivo de SQLite y el helper de rutas no declaraba los paquetes `runtime` y `strings`. Se quitaron los requisitos redundantes y se incorporaron ambos imports. |
| [#14](https://github.com/JavierGrecco/SOPTRAZ/actions/runs/46062502065) | `eda9fc3` | `go vet` Windows, macOS y Ubuntu; Race Detector | `store.go` contenía solo el bloque de imports (286 bytes): faltaban `Store`, `Open`, migraciones y funciones DSN | Error de integración introducido al reconstruir el blob: se creó una sustitución completa con solo imports en vez de modificar el bloque de imports. Restaurado el archivo completo desde el commit anterior y aplicado el import correcto en `8d677f5`. |
| [#23](https://github.com/JavierGrecco/SOPTRAZ/actions/runs/46065694412) | `125cd12` | Formato en Windows, macOS y Ubuntu | `internal/audit/checkpoint.go` no estaba formateado | Defecto de formato introducido al añadir las primitivas Ed25519. Race Detector y fuzzing pasaron. Corregido con `gofmt` en `bfe7f7b`; el run #24 volvió a verificarlo en los tres sistemas. |
| [#25](https://github.com/JavierGrecco/SOPTRAZ/actions/runs/46066212890) | `cea6909` | Tests en Windows, macOS, Ubuntu y Race Detector | Dos fixtures de regresión usaban `\\u0072ole` y `o\\u0077ner` (dos barras), que JSON interpreta como una barra literal seguida de texto, no como escapes Unicode equivalentes. | Error al generar los tests, no del decodificador: los nombres no eran duplicados después del parseo. Los logs muestran los mismos dos fallos en los cuatro jobs; fuzzing pasó. Se corrigieron los fixtures para usar un único escape JSON. |
| [#27](https://github.com/JavierGrecco/SOPTRAZ/actions/runs/46066682481) | `4f9a282` | Formato en los tres sistemas y Race Detector | `internal/strictjson/decode_test.go` contenía secuencias `\\t` y delimitadores de raw string escapados literalmente en las pruebas Unicode; `gofmt` informó `illegal character U+005C`. | Error de generación del archivo de pruebas, no del parser de producción. Los mismos defectos impidieron compilar en Windows, macOS, Ubuntu y Race Detector; el fuzzing separado pasó. La corrección reconstruye el bloque de pruebas como código Go normal y conserva los escapes JSON dentro de raw strings. |
| [#28](https://github.com/JavierGrecco/SOPTRAZ/actions/runs/46067113155) | `64205a3` | Control de formato en Windows, macOS y Ubuntu | `gofmt` encontró indentación de espacios en los nuevos tests de surrogate y una línea vacía redundante en `decode.go`. | La lógica ya compilaba: Race Detector y fuzzing pasaron. Se corrige únicamente formato, convirtiendo la indentación al estilo Go y eliminando la línea redundante. |
| [#33](https://github.com/JavierGrecco/SOPTRAZ/actions/runs/46068964686) | `92667a5` | Formato en tres sistemas, Race Detector y fuzzing | La refactorización conservó una segunda declaración de `CheckpointKeyID` y una prueba del resolver mantuvo el tipo anterior `ed25519.PublicKey`; también había tres archivos sin `gofmt`. | Defecto de integración del refactor, no cinco causas independientes. Se eliminó la duplicación, se migró el resolver y se reparó formato; #34 dejó pendiente solo la normalización de formato. |
| [#34](https://github.com/JavierGrecco/SOPTRAZ/actions/runs/46069340518) | `282adc0` | Formato en Windows, macOS y Ubuntu | `gofmt` detectó alineación de constantes, campos e imports de los tipos P-256. | El código compilaba: Race Detector y fuzzing pasaron. La corrección aislada llegó en `f55af4f` y fue aceptada en #35. |
| [#41](https://github.com/JavierGrecco/SOPTRAZ/actions/runs/46071331988) | `0c7e26d` | Formato en Ubuntu, macOS y Windows | `gofmt` detectó alineación de sentinels y campos del `Resolver` en `internal/modules/artifact/artifact.go`. | Defecto de formato de la primera entrega del resolver; Race Detector y fuzzing pasaron. Se aplicó `gofmt` sin cambiar lógica en `0d34763`; el run #42 dejó visible además una expectativa incorrecta en el test de ruta. |
| [#42](https://github.com/JavierGrecco/SOPTRAZ/actions/runs/46071468643) | `0d34763` | `go test` macOS y Windows; Ubuntu pasó | `TestResolveVerifiesInstalledArtifact` comparaba `ResolvedArtifact.Path` contra el path original de `t.TempDir()`. `NewResolver` usa `EvalSymlinks`, por lo que macOS devolvió `/private/...` en vez del alias `/var/...`; Windows también normalizó la ruta. | Fallo del fixture, no del hash/resolver: esperaba una ruta no canonicalizada. Race Detector y fuzzing pasaron. Corregido usando `filepath.EvalSymlinks(path)` para la expectativa; #43 validó el arreglo en los cinco jobs. |
| [#48](https://github.com/JavierGrecco/SOPTRAZ/actions/runs/46072865911) | `aee5ec2` | Formato en Windows, macOS y Ubuntu; Race Detector | La migración a `os.Root` dejó una separación en blanco faltante antes de un comentario (`gofmt`) y cinco pruebas usaban `err =` sin declarar la variable después de migrar al helper que crea el resolver. Race Detector detectó los mismos errores de compilación; fuzzing pasó. | Dos defectos de integración en los archivos nuevos del resolver/tests, no un fallo de `os.Root`. Se añadió `:=` en las pruebas, se corrigió formato y #49 validó los cinco jobs. |
| [#52](https://github.com/JavierGrecco/SOPTRAZ/actions/runs/46073840120) | `4b93557` | Formato en los tres sistemas y Race Detector | La edición que introdujo SemVer dañó la declaración de regex y duplicó parte del encabezado dentro de `artifact.go`; el parser Go informó `expected type`, `illegal character '?'` y declaraciones fuera de lugar. | Defecto de construcción del fuente, no del esquema JSON ni del resolver. Fuzzing pasó; los paquetes no pudieron compilar. |
| [#53](https://github.com/JavierGrecco/SOPTRAZ/actions/runs/46073939230) | `436344a` | Formato en Ubuntu/macOS y Race Detector | Persistía la corrupción de `artifact.go`; el commit cambió el esquema/tests pero no restauró el paquete Go. | Repetición de la misma regresión raíz de #52. |
| [#54](https://github.com/JavierGrecco/SOPTRAZ/actions/runs/46074231305) | `8be0986` | Formato/compilación y Race Detector | Un segundo intento de restauración volvió a insertar el texto del paquete dentro de la declaración de regex, dejando encabezados duplicados y sintaxis Go inválida. | Repetición del defecto de construcción automatizada. Se restauró desde `7c4177f`, último commit verde, y se verificó que hubiera un solo paquete y una sola función `Resolve` antes de publicar. |
| [#55](https://github.com/JavierGrecco/SOPTRAZ/actions/runs/46074536789) | `3e78fed` | Formato en Windows, macOS y Ubuntu; Race Detector y fuzzing pasaron | `gofmt` pidió alinear campos nuevos del fixture `testDescriptor`. | Defecto de formato de pruebas únicamente; producción compiló y Race Detector/fuzzing pasaron. Se ajustó el fixture y #56 verificó los cinco jobs. |
| [#59](https://github.com/JavierGrecco/SOPTRAZ/actions/runs/46075632934) | `cb3c5e1` | Formato en Windows, macOS y Ubuntu; Race Detector y fuzzing pasaron | `gofmt` pidió alinear los campos `name` e `invalid` del fixture de `TestValidateArtifactRejectsUnsafePathAndCredentials` en `internal/app/cli/cli_test.go`. | Defecto de formato del test, no de validación semántica; se alineó el campo y #60 cerró los cinco jobs. |

## Ejecuciones exitosas de referencia

| Run | Commit | Resultado y utilidad |
|---|---|---|
| [#2](https://github.com/JavierGrecco/SOPTRAZ/actions/runs/46057813655) | `f1d4254` | Windows, macOS, Ubuntu y Race Detector verdes después de corregir el formato de los archivos Go iniciales. |
| [#4](https://github.com/JavierGrecco/SOPTRAZ/actions/runs/46058857315) | `8fb8f5f` | Los cuatro jobs verdes después de completar el grafo de dependencias de JSON Schema. |
| [#5](https://github.com/JavierGrecco/SOPTRAZ/actions/runs/46059065782) | `2cdc448` | Los cuatro jobs verdes en la base previa a la implementación persistente SQLite. |
| [#12](https://github.com/JavierGrecco/SOPTRAZ/actions/runs/46061389071) | `ccc07a7` | Los cuatro jobs verdes después de corregir la URI de archivos SQLite en Windows. |
| [#15](https://github.com/JavierGrecco/SOPTRAZ/actions/runs/46062674995) | `8d677f5` | Los cuatro jobs verdes después de restaurar el archivo completo store.go; incluye módulo, formato, vet, pruebas multiplataforma y Race Detector. |
| [#16](https://github.com/JavierGrecco/SOPTRAZ/actions/runs/46063268875) | `e9ac1e6` | Los cuatro jobs verdes tras fijar las acciones por SHA, ejecutar tests sin caché y ampliar los casos SQLite para UNC, caracteres reservados, REPLACE y cabecera manipulada. |
| [#17](https://github.com/JavierGrecco/SOPTRAZ/actions/runs/46063349335) | PR Dependabot #2 | Los cuatro jobs verdes al probar setup-go v7.1.0 antes de integrarlo. |
| [#18](https://github.com/JavierGrecco/SOPTRAZ/actions/runs/46063592417) | `0787433` | Los cuatro jobs verdes tras actualizar la documentación de la auditoría de CI. |
| [#19](https://github.com/JavierGrecco/SOPTRAZ/actions/runs/46063747648) | `b71fbe9` | Los cuatro jobs verdes tras integrar setup-go v7.1.0 en main. |
| [#20](https://github.com/JavierGrecco/SOPTRAZ/actions/runs/46064474486) | `074c47f` | Los cuatro jobs verdes tras incorporar ADR-0013 y el diseño de checkpoint firmado / bundle Field → Hub. |
| [#21](https://github.com/JavierGrecco/SOPTRAZ/actions/runs/46065064799) | `268b6cd` | Los cinco jobs verdes: módulo, formato, vet, tests Windows/macOS/Ubuntu, Race Detector y fuzz de payloads JSON (16.810 ejecuciones, 66 casos interesantes nuevos, sin fallo). |
| [#22](https://github.com/JavierGrecco/SOPTRAZ/actions/runs/46065386846) | `cb3c381` | Los cinco jobs verdes tras actualizar la revisión de CI y el estado del endurecimiento de payloads. |
| [#24](https://github.com/JavierGrecco/SOPTRAZ/actions/runs/46065887175) | `bfe7f7b` | Los cinco jobs verdes después de aplicar `gofmt` a las primitivas de checkpoint Ed25519. El run #23 anterior había fallado solo en formato; Race Detector y fuzzing ya estaban verdes. |
| [#26](https://github.com/JavierGrecco/SOPTRAZ/actions/runs/46066404539) | `0596d38` | Los cinco jobs verdes después de corregir los dos fixtures de nombres Unicode escapados que habían fallado en #25. |
| [#29](https://github.com/JavierGrecco/SOPTRAZ/actions/runs/46067291694) | `d4f5cd3` | Los cinco jobs verdes tras normalizar los tests de surrogate UTF-16. |
| [#30](https://github.com/JavierGrecco/SOPTRAZ/actions/runs/46067561755) | `0ec0e0a` | Los cinco jobs verdes al rechazar claves JSON duplicadas en eventos SQLite persistidos. |
| [#31](https://github.com/JavierGrecco/SOPTRAZ/actions/runs/46067979232) | `4043e4b` | Los cinco jobs verdes al verificar snapshots consistentes de SQLite durante Append concurrente. |
| [#32](https://github.com/JavierGrecco/SOPTRAZ/actions/runs/46068406386) | `d0596e1` | Los cinco jobs verdes al construir checkpoints desde `VerifiedSnapshot`. |
| [#35](https://github.com/JavierGrecco/SOPTRAZ/actions/runs/46069664170) | `f55af4f` | Los cinco jobs verdes; normalización de formato que cierra el run #34. |
| [#36](https://github.com/JavierGrecco/SOPTRAZ/actions/runs/46069907829) | `9a6ed42` | Los cinco jobs verdes; la firma generada se verifica contra la clave pública devuelta por el signer. |
| [#37](https://github.com/JavierGrecco/SOPTRAZ/actions/runs/46070417666) | `1179761` | Los cinco jobs verdes al exponer `validate checkpoint` y admitir ambas firmas en manifiestos estables. |
| [#38](https://github.com/JavierGrecco/SOPTRAZ/actions/runs/46070597217) | `02fdea0` | Los cinco jobs verdes tras documentar ADR-0014 y sincronizar el modelo criptográfico. |
| [#39](https://github.com/JavierGrecco/SOPTRAZ/actions/runs/46070833159) | `4962b84` | Los cinco jobs verdes tras sincronizar roadmap, límites de módulos y revisión de CI hasta #38. |
| [#40](https://github.com/JavierGrecco/SOPTRAZ/actions/runs/46071004167) | `5a86713` | Los cinco jobs verdes; se rechazan parámetros incompletos de P-256 sin panic. |
| [#43](https://github.com/JavierGrecco/SOPTRAZ/actions/runs/46071637678) | `3d264d1` | Los cinco jobs verdes tras comparar la ruta esperada del test en forma canonicalizada. |
| [#44](https://github.com/JavierGrecco/SOPTRAZ/actions/runs/46071816981) | `03faaa6` | Los cinco jobs verdes; se rechazan componentes de ruta no portables/reservados de Windows en cualquier plataforma. |
| [#45](https://github.com/JavierGrecco/SOPTRAZ/actions/runs/46072264269) | `cb69391` | Cinco jobs verdes tras documentar resolver y puerta segura de integración. |
| [#46](https://github.com/JavierGrecco/SOPTRAZ/actions/runs/46072307338) | `5f082cd` | Cinco jobs verdes tras sincronizar roadmap y revisión de CI hasta #44. |
| [#47](https://github.com/JavierGrecco/SOPTRAZ/actions/runs/46072591187) | `88578f7` | Cinco jobs verdes tras añadir confinamiento de rutas bajo la raíz administrada. |
| [#49](https://github.com/JavierGrecco/SOPTRAZ/actions/runs/46073046521) | `293ca99` | Cinco jobs verdes al migrar a `os.Root` y sincronizar `Close` con resoluciones concurrentes. |
| [#50](https://github.com/JavierGrecco/SOPTRAZ/actions/runs/46073235441) | `179a741` | Cinco jobs verdes; cierre idempotente, rechazo de uso posterior y test concurrente aprobado por Race Detector. |
| [#51](https://github.com/JavierGrecco/SOPTRAZ/actions/runs/46073431042) | `7c4177f` | Cinco jobs verdes; la API pública deriva la plataforma real y valida combinaciones SO/arquitectura. |
| [#56](https://github.com/JavierGrecco/SOPTRAZ/actions/runs/46074662090) | `a994401` | Cinco jobs verdes tras restaurar el resolver desde el último commit verde, integrar descriptor v1 y validar SemVer/tamaño con fixture formateado. |
| [#57](https://github.com/JavierGrecco/SOPTRAZ/actions/runs/46075075169) | `fb70b55` | Cinco jobs verdes tras sincronizar contrato de artefactos, arquitectura y roadmap. |
| [#60](https://github.com/JavierGrecco/SOPTRAZ/actions/runs/46075788299) | `ecf0c01` | Cinco jobs verdes; la CLI combina JSON Schema con validación semántica Go y rechaza traversal y URLs con credenciales. |
| [#61](https://github.com/JavierGrecco/SOPTRAZ/actions/runs/46076562159) | `079d240` | Cinco jobs verdes con Go 1.27.4; se prueba rechazo de rutas terminadas en `/`. |

## Ejecuciones adicionales del PR #48 (2026-11-28)

Estas ejecuciones son posteriores al alcance histórico de 65 runs cerrado el 27-11-2026; se registran por separado y no cambian aquel recuento.

| Run | SHA | Resultado | Causa / verificación |
|---|---|---|---|
| [#346](https://github.com/JavierGrecco/SOPTRAZ/actions/runs/46167386331) | `10a52eb` | Falló formato | Cuatro archivos Go nuevos tenían líneas vacías redundantes y el mapa de esquemas necesitaba alineación `gofmt`. Fuzzing e higiene pasaron; la matriz de plataformas se detuvo en el paso de formato. |
| [#347](https://github.com/JavierGrecco/SOPTRAZ/actions/runs/46167477978) | `28aee40` | **6/6 aprobados** | Se corrigió formato y pasaron Windows, macOS, Ubuntu, Race Detector, fuzzing e higiene. Esta ejecución es previa al último ajuste de un fixture de control-character. |
| [#348](https://github.com/JavierGrecco/SOPTRAZ/actions/runs/46167625438) | `cf28693` | **6/6 aprobados** | Head actual del PR #48: Windows, macOS, Ubuntu, Race Detector, fuzzing e higiene. Incluye la prueba que inyecta un carácter de control real en un argumento fijo y verifica su rechazo. |

El primer intento #346 no se cuenta como aprobación. La validación final del PR #48 es #348, ejecutada sobre el SHA exacto `cf28693af55d148078da0a03024ed8d9913b3d90`.

## Causas raíz y correcciones permanentes

### 1. Formato Go

`gofmt -l` encontró archivos no normalizados en la primera base, y luego en los tests nuevos. Los errores de parser causados por los escapes inválidos se presentaban dentro de la misma puerta de formato, pero no eran un simple cambio estilístico: el compilador no podía analizar el fuente. El run #28 volvió a detectar exclusivamente formato en el bloque final de `decode_test.go` y una línea vacía extra en `decode.go`.

**Corrección permanente:** CI conserva la comprobación y ahora imprime `gofmt -d .` para exponer el diff exacto. No se deshabilitó ni se relajó el paso.

### 2. Grafo de módulos y checksums Go

El texto `go: updates to go.mod needed; to update it: go mod tidy` significa que el manifiesto declarado no describe el conjunto de requisitos que el cargador necesita para construir el módulo. El run #3 mostró que JSON Schema v6.0.3 necesitaba `golang.org/x/text v0.14.0`, que se incorporó. Los runs #6 a #8 mostraron que faltaban las dos sumas del módulo `modernc.org/sqlite v1.63.0`. El run #13 detectó el caso inverso: `github.com/google/pprof` y `modernc.org/fileutil` estaban declarados redundantemente aunque ya pertenecían al grafo transitivo del driver.

**Corrección permanente:** CI ejecuta `go mod tidy -diff` en Ubuntu. Ese modo compara el resultado de tidy sin modificar `go.mod` ni `go.sum`, y falla si hay diferencias. También ejecuta `go mod verify` para comprobar los módulos descargados.

### 3. Construcción de código de prueba y helpers

Los primeros tests de SQLite se construyeron con delimitadores JSON escapados de forma incorrecta, y después quedó un doble escape en el JSON generado por `fmt.Sprintf`. Las salidas exactas fueron `illegal character U+005C` y errores sintácticos derivados, antes de que comenzaran las pruebas SQLite. El run #25 repitió el patrón por escapes Unicode mal generados; el #27 lo repitió por secuencias `\\t` y delimitadores raw mal escapados en el nuevo test de Unicode. En ambos casos falló el código de prueba, no el parser; el run #26 corrigió #25. Más adelante, en el run #13, el nuevo helper de rutas llamó a `runtime.GOOS` y a `strings.ReplaceAll`/`strings.HasPrefix` sin importar los paquetes `runtime` y `strings`; `go vet` y Race Detector lo detectaron en compilación.

**Corrección permanente:** los fixtures usan strings Go válidos, el helper declara sus imports y los casos de concurrencia se compilan y pasan con Race Detector y en los tres runners.

### 4. URI de SQLite en Windows

El código original usaba `url.URL{Scheme: "file", Path: "C:/..."}`. `net/url` serializa el path sin barra inicial como `file://C:/...`; SQLite interpreta `C:` como autoridad y lo rechaza. SQLite espera la letra de unidad dentro del path: `file:///C:/...`.

**Corrección permanente:** el path se normaliza antes de serializarlo. Se cubren rutas con unidad Windows, unidad con barras, UNC, POSIX, caracteres reservados y rutas relativas; además, hay un test de integración que abre, escribe y verifica una base desde una ruta relativa real.

### 5. Sustitución accidental de un archivo fuente completo

El run #14 fue introducido por una corrección de integración nuestra: el blob de internal/storage/sqliteaudit/store.go se construyó con el bloque de imports (286 bytes) y se publicó como si fuera el archivo completo. Por eso los tres jobs go vet y Race Detector reportaron identificadores inexistentes como Store, Open, ErrCorruptChain y helpers DSN. No fue un problema de SQLite ni de los runners: el archivo había perdido realmente su implementación.

**Corrección permanente:** se restauró el archivo completo desde el commit anterior, que conservaba el ledger, y se aplicaron únicamente los imports necesarios en 8d677f5. El run #15 validó esa restauración en Windows, macOS, Ubuntu y Race Detector. Para evitar repetirlo, las correcciones deben operar sobre el archivo completo recuperado, inspeccionar el diff y comprobar la presencia de definiciones críticas antes de crear el commit.

### 6. Alineación gofmt tras el squash de regresiones SQLite (CI #552)

PR #71 añadió tres casos de prueba para corrupción de las relaciones delegadas persistidas. El merge squash `9d5b894b554ffafdc9b4032c270e7a19bfc314d8` dejó los campos del struct de casos sin la alineación que aplica `gofmt` de Go 1.27.4. El CI #552, sobre ese SHA exacto de `main`, falló en Windows, macOS y Ubuntu durante la puerta de formato, antes de ejecutar `go vet` o `go test`. Race Detector, fuzzing e higiene de ramas sí aprobaron; no se atribuye a un fallo funcional de SQLite ni de las assertions.

**Corrección:** PR #72 hizo únicamente el ajuste de alineación del struct. El CI #553 aprobó 6/6 sobre el head exacto `2603c28d4ad509b44d1ce84dff9ed5bd73a18cef` (Windows, macOS ARM64, Ubuntu, Race Detector, fuzzing e higiene). Después del squash, el CI #555 también aprobó 6/6 sobre el `main` resultante `db822895b3e4609650040e23b05ae115796cfe21`. Por lo tanto, el fallo quedó corregido y verificado tanto en el head del PR correctivo como en el commit integrado. El run #549 no se usa como evidencia para el head final de PR #71; se conserva la evidencia específica de #552, #553 y #555.

Referencias: [CI #552](https://github.com/JavierGrecco/SOPTRAZ/actions/runs/46204330924) · [PR #72](https://github.com/JavierGrecco/SOPTRAZ/pull/72) · [CI #553](https://github.com/JavierGrecco/SOPTRAZ/actions/runs/46204465911) · [CI #555](https://github.com/JavierGrecco/SOPTRAZ/actions/runs/46204595153).

### 8. Fallo transitorio de Branch hygiene #48 y resiliencia de la API

El workflow separado **Branch hygiene** (#48, `46205734674`, sobre `main` `0eaae329fd07467657a6e3ef55e892adcc5779e9`) pasó sus nueve tests de política y comenzó el inventario. Conservó correctamente la rama por defecto, la rama con PR abierto y la rama documental con commits exclusivos. Al consultar `GET /compare/...`, GitHub cerró la conexión HTTPS: `TypeError: fetch failed`, causa `UND_ERR_SOCKET: other side closed`. El job abortó con código 1. No fue una decisión de borrado ni una violación de las reglas de poda; no se registraron borrados posteriores al error.

**Corrección integrada en PR #78:** `fetchWithRetry` añade tres intentos, backoff exponencial acotado para fallos de transporte y respeto literal de `Retry-After`; reintenta códigos de red conocidos y estados 408/425/429/5xx, pero no errores permanentes 403/404 ni errores de programación. Las respuestas transitorias descartadas se cancelan best-effort. El DELETE permite 404 como estado idempotente si una solicitud anterior borró la rama pero se perdió la respuesta; las comprobaciones de SHA vivo, protección y PR abierta siguen ejecutándose antes de borrar. Cinco tests nuevos se sumaron a los nueve existentes: 14/14.

PR #78 pasó 6/6 sobre su head final `10f977af304b90b17f33728a1eba6c8d21967797` (CI #568) y se integró como `be9a0ff6595da0ce661b0b94ce051c09261d8a96`. El CI posterior al squash de `main` (#571) también pasó 6/6. La ejecución posterior de Branch hygiene #49 (`46206644030`) pasó y finalizó `deleted=2, skipped=4`: eliminó la rama de PR #78 ya fusionada (SHA exacto) y `test/offline-terminating-delegation` (sin commits ahead); conservó `fix/tuf-crash-stage-recovery` por PR #31 abierto y `docs/offline-verifier-status` por commits exclusivos. La política no se debilitó.

Referencias: [Branch hygiene #48](https://github.com/JavierGrecco/SOPTRAZ/actions/runs/46205734674) · [PR #78](https://github.com/JavierGrecco/SOPTRAZ/pull/78) · [CI #568](https://github.com/JavierGrecco/SOPTRAZ/actions/runs/46206423082) · [CI #571](https://github.com/JavierGrecco/SOPTRAZ/actions/runs/46206644031) · [Branch hygiene #49](https://github.com/JavierGrecco/SOPTRAZ/actions/runs/46206644030).
### 9. Alineación gofmt en replay firmado de path hash (PR #79)

PR #79 añadió una integración TUF firmada para comparar dos órdenes de delegación (`path_hash_prefixes` antes del glob y glob antes del prefijo), con un candidato anterior de prefijo no coincidente. La primera cabeza `b3f1631ff2fb32d351c8f8055341ff8ec75418a4` falló en la puerta de formato de Windows, macOS y Ubuntu: dos bloques del fixture (`map[string][]byte` y struct de casos) no estaban alineados exactamente con `gofmt` de Go 1.27.4. Los tres jobs de plataforma se detuvieron antes de `go vet`/tests; Race Detector, fuzzing e higiene de política aprobaron. No hubo fallo funcional demostrado en esa ejecución.

**Corrección:** el commit `19ffe3e7c70650897f01ccd6272c7c13b4255b28` aplicó únicamente los dos ajustes canónicos que indicó `gofmt`. CI #577 aprobó 6/6 sobre ese head exacto: Windows, macOS ARM64, Ubuntu, Race Detector, fuzzing e higiene. El PR se integró por squash como `9937e52667a2bb8a5158b2bd9794d3f24ebb3ff6`; CI post-squash #578 también aprobó 6/6 sobre `main`. La poda #51 pasó 14/14 tests y retiró la rama del PR #79 tras validar el SHA fusionado. No se modificó código de producción, configuración ni dependencias.

Referencias: [CI #576](https://github.com/JavierGrecco/SOPTRAZ/actions/runs/46224855914) · [PR #79](https://github.com/JavierGrecco/SOPTRAZ/pull/79) · [CI #577](https://github.com/JavierGrecco/SOPTRAZ/actions/runs/46224909774) · [CI #578](https://github.com/JavierGrecco/SOPTRAZ/actions/runs/46225045164) · [Branch hygiene #51](https://github.com/JavierGrecco/SOPTRAZ/actions/runs/46225045155).
### 10. Fuzzing continuo del grafo de delegaciones TUF (PR #84)

PR #84 añadió `FuzzResolveTargetPathBoundedDelegationGraphs` y extendió el job de fuzzing de CI para ejecutar dos campañas independientes de 10 segundos: normalización de payload de auditoría y grafos sintéticos de delegaciones TUF. El generador acota los grafos a seis roles e incluye ciclos/auto-referencias, múltiples padres/roles compartidos, `terminating`, rutas coincidentes/no coincidentes, targets presentes/ausentes y presupuestos variables. Las propiedades comprobadas son ausencia de panic, referencias solo a roles generados, límite de visitas `maxDelegations+1`, errores tipados y correspondencia entre target y rol seleccionado.

**Intentos intermedios y causa raíz:**

- Run #585 (`226ca82ddc34edef76330cb43fe8c9d6076f1260`) no creó jobs. El primer bloque YAML `fuzz` había quedado malformado al escribir los selectores de ejecución; se reescribió el job completo, evitando el carácter `$` y usando una expresión regular deliberadamente no coincidente (`-run=^a^`) para que la campaña ejecute solo el fuzz target.
- Run #587 (`3e4bf90b0287c1e8f8817499466a9461da924b3e`): el job de fuzzing y las puertas Race/Hygiene aprobaron, pero Windows, macOS y Ubuntu fallaron en `gofmt` por una línea en blanco extra antes de la nueva función fuzz. `go vet` y tests no llegaron a ejecutarse en esas tres plataformas.

**Corrección y resultado:** se retiró exactamente la línea vacía sobrante en `tufdelegation_test.go`. CI #588 aprobó 6/6 sobre el head exacto `4c7790d2f51c90cb0983c34efecfef8d9ef8dff5` (Windows, macOS ARM64, Ubuntu, Race Detector, ambos fuzz targets e higiene). El squash `17bc4dbee2d0e395bbe5a1389672acf72b088ae8` pasó CI #589 6/6 en `main`. En el fuzz post-merge, el target de auditoría ejecutó 54.403 casos; el grafo de delegaciones ejecutó 70.144 casos y generó 47 entradas interesantes nuevas, sin fallos. Branch hygiene #55 aprobó 14/14 tests y retiró solo la rama ya fusionada del PR #84 (`deleted=1, skipped=3`), preservando PR #31 y la rama documental con commits exclusivos.

El fuzz cubre el resolver puro sobre grafos sintéticos; no sustituye las pruebas TUF firmadas ni el fuzz futuro de metadata autenticada y snapshots SQLite. No se modificó código de producción ni dependencias.

Referencias: [Run #585](https://github.com/JavierGrecco/SOPTRAZ/actions/runs/46226546503) · [Run #587](https://github.com/JavierGrecco/SOPTRAZ/actions/runs/46226788059) · [PR #84](https://github.com/JavierGrecco/SOPTRAZ/pull/84) · [CI #588](https://github.com/JavierGrecco/SOPTRAZ/actions/runs/46226897965) · [CI #589](https://github.com/JavierGrecco/SOPTRAZ/actions/runs/46227031388) · [Branch hygiene #55](https://github.com/JavierGrecco/SOPTRAZ/actions/runs/46227031366).
## Contraste con documentación y proyectos expertos

1. La [referencia oficial de módulos Go](https://go.dev/ref/mod#go-mod-tidy) explica que `go mod tidy` agrega requisitos y checksums necesarios, y documenta `-diff` como comprobación de solo lectura que devuelve un código no cero cuando hay diferencias.
2. La [documentación oficial de URI de SQLite](https://www.sqlite.org/uri.html) especifica que una autoridad no vacía solo puede ser vacía o `localhost` (salvo compilaciones especiales con soporte UNC) y que las rutas Windows absolutas usan el patrón `/X:/...`.
3. El proyecto [Dicklesworthstone/beads_viewer, issue #198](https://github.com/Dicklesworthstone/beads_viewer/issues/198) reportó exactamente `invalid uri authority: E:%5C...`. Su autor confirmó la reproducción y la corrigió en [commit 5845a0e](https://github.com/Dicklesworthstone/beads_viewer/commit/5845a0e112c42fd865193e585d7b1e752992ee71), usando una función de normalización aislada y tests para drive, UNC, relativo y POSIX. SOPTRAZ adopta esa estrategia de normalización y amplía la verificación con apertura y escritura real.
4. El propio [modernc.org/sqlite v1.63.0](https://github.com/modernc-org/sqlite/tree/v1.63.0) documenta que el driver es pure Go/no-CGO, pero distribuye un grafo transitivo y componentes SQLite generados. Por eso se deben mantener checksums, SBOM y avisos de terceros antes de empaquetar Field.
5. La [guía de Go Modules](https://go.dev/wiki/Modules) recomienda `go mod tidy` para poner el manifiesto en un estado coherente y recuerda que tidy considera tests, combinaciones de plataforma y build tags, no solo el build que está corriendo en el SO actual.
6. La [documentación oficial de Go para `encoding/json`](https://pkg.go.dev/encoding/json) confirma que el decodificador tradicional sustituye UTF-8 inválido y pares sustitutos UTF-16 inválidos por U+FFFD; el [RFC 8259, sección 8.2](https://www.rfc-editor.org/rfc/rfc8259#section-8.2) advierte que el resultado de procesar sustitutos aislados es impredecible. El paquete interno `strictjson` rechaza esos escapes, además de claves duplicadas, UTF-8 inválido, documentos concatenados y profundidad excesiva.

## Controles de CI reforzados tras la auditoría

- `go mod tidy -diff` y `go mod verify` se ejecutan como puerta temprana en Ubuntu. `tidy -diff` carga también tests, tags y archivos específicos de plataforma según la semántica de Go Modules, por lo que no se necesita repetirlo en los tres SO.
- Las acciones de CI pasan de referencias por tag a SHAs completos verificados: `actions/checkout` v7.0.1 y `actions/setup-go` v7.1.0. Checkout usa `persist-credentials: false` porque el workflow solo necesita leer el repo.
- `GOTOOLCHAIN=local` obliga a usar el toolchain instalado por `setup-go`; no permite que el proceso cambie silenciosamente de toolchain.
- `go test -count=1` y `go test -race -count=1` fuerzan ejecución fresca en cada run.
- `cancel-in-progress: false` impide que un push nuevo cancele un CI que ya está validando un commit.
- Se mantienen límites de tiempo explícitos para jobs y actualización automática de dependencias vía Dependabot.

## Puertas de calidad que quedan activas

- Formato obligatorio; si falla, se muestra el diff.
- Módulo y checksums deben estar sincronizados (`go mod tidy -diff`).
- Los módulos descargados deben verificar su contenido (`go mod verify`).
- `go vet ./...` y `go test ./...` en Windows, macOS y Ubuntu.
- `go test -race ./...` en Ubuntu.
- No se aceptan fallos de una plataforma como "no aplicables": el objetivo de SOPTRAZ Field es Windows, macOS y Linux.

## Límites de esta auditoría

Las 65 ejecuciones examinadas corresponden al historial disponible del repositorio al 2026-11-27: 60 pushes, un PR de Dependabot y cuatro ejecuciones dinámicas. El run #17 corresponde al PR; los cuatro runs dinámicos se identifican por separado y no se mezclan con los pushes. No se afirma que se hayan ejecutado pruebas locales en el Mac del usuario. Los runs #52–#54 se cuentan como una regresión raíz de construcción de `artifact.go`; #55 fue formato del fixture; #59 fue formato de la tabla de casos de CLI. La evidencia proviene de GitHub runners y de los logs asociados a los commits citados.
## Apéndice histórico: diagnósticos de CI rescatados del PR #31 — 2026-11-28

Estos runs pertenecen a commits de la rama draft fix/tuf-crash-stage-recovery, no al main actual. Se conservan por su valor de causa raíz; **no validan el SHA actual ni justifican recuperar el código antiguo**. Los componentes ya fueron reimplementados, endurecidos e integrados por PRs posteriores. La matriz vigente sigue siendo la del SHA exacto de cada PR y post-merge.

| Área | Runs y causa raíz | Corrección / evidencia histórica |
|---|---|---|
| Diagnósticos de Artifact Resolver | [#229](https://github.com/JavierGrecco/SOPTRAZ/actions/runs/46108582041) falló formato y compilación Race por alineación, línea en blanco y helpers ausentes; [#230](https://github.com/JavierGrecco/SOPTRAZ/actions/runs/46108689091) confirmó que faltaba el recorder simulado y el helper constructor. | Se incorporó recorder concurrency-safe y pruebas de discrepancias/symlinks, ausencia de incidentes para errores esperables y logger fallido sin alterar el error de integridad. [#231](https://github.com/JavierGrecco/SOPTRAZ/actions/runs/46108768491) pasó 6/6. |
| Diagnósticos TUF y equivocation | [#233](https://github.com/JavierGrecco/SOPTRAZ/actions/runs/46109357908) y [#235](https://github.com/JavierGrecco/SOPTRAZ/actions/runs/46109620894) fallaron únicamente por líneas en blanco redundantes. | [#234](https://github.com/JavierGrecco/SOPTRAZ/actions/runs/46109406525) y [#236](https://github.com/JavierGrecco/SOPTRAZ/actions/runs/46109708061) pasaron 6/6; cubrieron silencio ante falta de timestamp, aceptación de bytes idénticos y rechazo de contenidos distintos para una misma versión de root. El contrato actual está en el TUFClient de main. |
| Fallos del rollback journal SQLite | [#238](https://github.com/JavierGrecco/SOPTRAZ/actions/runs/46110054324) tuvo errores de formato; [#239](https://github.com/JavierGrecco/SOPTRAZ/actions/runs/46110171279) pasó formato/vet pero el VFS de prueba no abría la DB en Windows/macOS (SQLITE_CANTOPEN, código 14). | Se corrigieron separación de path y parámetros URI (vfs, _txlock) y canonicalización de la raíz temporal. [#240](https://github.com/JavierGrecco/SOPTRAZ/actions/runs/46110424318) pasó 6/6. La extensión a commits de generación tuvo otro fallo de formato en [#242](https://github.com/JavierGrecco/SOPTRAZ/actions/runs/46110831847), corregido en [#243](https://github.com/JavierGrecco/SOPTRAZ/actions/runs/46110980146), que pasó 6/6 y verificó rollback de CommitGeneration ante vfs.ErrFull y File.Sync fallido. |
| Redacción de secretos y recuperación abrupta | [#298](https://github.com/JavierGrecco/SOPTRAZ/actions/runs/46157286094) detectó formato en el nuevo test; [#299](https://github.com/JavierGrecco/SOPTRAZ/actions/runs/46157486675) pasó 6/6. | [#301](https://github.com/JavierGrecco/SOPTRAZ/actions/runs/46157675724) amplió secretos Bearer/access-token; [#303](https://github.com/JavierGrecco/SOPTRAZ/actions/runs/46157828107) alineó ADR/contratos; [#304](https://github.com/JavierGrecco/SOPTRAZ/actions/runs/46158152696) pasó 6/6 con terminación real de proceso hijo y recuperación idempotente. |
| Locks y composición de diagnósticos | [#309](https://github.com/JavierGrecco/SOPTRAZ/actions/runs/46158425815) pasó 6/6 al matar desde el padre al hijo dueño del lock TUF y verificar liberación por el SO y limpieza limitada al repositorio. [#312](https://github.com/JavierGrecco/SOPTRAZ/actions/runs/46158971673) fue cancelado por cambio de head; no se cuenta como fallo ni aprobación. | [#313](https://github.com/JavierGrecco/SOPTRAZ/actions/runs/46159045739) pasó 6/6 con el logger TXT real en Artifact/TUF, redacción de datos sensibles y liberación del lock si falla el constructor. |
| Policy de tiempo confiable | [#320](https://github.com/JavierGrecco/SOPTRAZ/actions/runs/46160697343), [#324](https://github.com/JavierGrecco/SOPTRAZ/actions/runs/46160828341) y [#327](https://github.com/JavierGrecco/SOPTRAZ/actions/runs/46160938598) mostraron formato, referencias obsoletas a AcceptedTime.Sources y una línea en blanco adicional. | Se actualizó a AcceptedTime.Evidence para preservar procedencia/digests y se corrigió gofmt; [#329](https://github.com/JavierGrecco/SOPTRAZ/actions/runs/46161082788) pasó 6/6. |
| Proveedor Roughtime de laboratorio | [#332](https://github.com/JavierGrecco/SOPTRAZ/actions/runs/46163231266): formato y dependencia transitiva; [#333](https://github.com/JavierGrecco/SOPTRAZ/actions/runs/46163609877): jerarquía de timeout inválida en el fixture; [#335](https://github.com/JavierGrecco/SOPTRAZ/actions/runs/46164034016): la biblioteca no podía emitir el fixture fuera de MINT/MAXT; [#337](https://github.com/JavierGrecco/SOPTRAZ/actions/runs/46164526420): formato. | Se fijó y verificó la dependencia, se corrigió la jerarquía de timeouts y se generó un paquete de laboratorio con SREP/CERT válidos pero delegación incompatible, sin debilitar el verificador. [#334](https://github.com/JavierGrecco/SOPTRAZ/actions/runs/46163752596), [#338](https://github.com/JavierGrecco/SOPTRAZ/actions/runs/46164614462), [#339](https://github.com/JavierGrecco/SOPTRAZ/actions/runs/46165009603) y [#342](https://github.com/JavierGrecco/SOPTRAZ/actions/runs/46165410680) pasaron 6/6; [#341](https://github.com/JavierGrecco/SOPTRAZ/actions/runs/46165299058) fue solo formato. |

La evidencia posterior e integrada de estas capacidades está registrada en active-work.md: diagnósticos (#54/#59), locks y recuperación de stages (#57), trust-store SQLite (#55/#65/#66), política temporal (#53), Roughtime (#63), verificador offline (#68) y finalización temporal exacta (#70). Los números de runs históricos anteriores sirven para reconstruir fallos, no para sustituir los CI de esos PRs integrados ni la validación vigente.

## 11. Puerto efímero UDP fuera del rango TCP en Windows — fixture Roughtime (PR #103)

PR #103 actualizó el fixture TestRoughtimeProviderFallsBackToTCPWhenUDPDoesNotRespond. La ejecución inicial #643 falló solo en el job Windows (SHA 66908e173176556f0dafae58c78f0e152f3a8b0e): newRTPTCPWitnessAt intentó abrir el listener TCP en el mismo número de puerto que previamente se había reservado con un socket UDP. WinSock devolvió WSAEACCES (“An attempt was made to access a socket in a way forbidden by its access permissions”) al hacer bind TCP.

La causa no estaba en el proveedor, la firma, el protocolo RFC 10049 ni el fallback: el test falló al iniciar el servidor TCP, antes de enviar una solicitud UDP o verificar una respuesta. La premisa del fixture —que un puerto efímero asignado por UDP siempre puede reutilizarse para TCP— no es válida en Windows: algunos rangos de puertos excluidos para TCP pueden solaparse con asignaciones UDP.

**Corrección integrada:** PR #103 (squash 4e04ab1acb8ee5938a16ba5af850f93ce136552d) mantiene un socket UDP silencioso reservado en su propio puerto y crea el listener TCP con un puerto efímero independiente. El test configura ambos endpoints del testigo por separado; conserva el objetivo de forzar el timeout UDP y completar dos pasadas con respuestas TCP firmadas. No altera código productivo, política criptográfica, timeout ni reglas de aceptación.

| Run | SHA | Resultado | Lectura |
|---|---|---|---|
| [#643](https://github.com/JavierGrecco/SOPTRAZ/actions/runs/46297466418) | 66908e173176556f0dafae58c78f0e152f3a8b0e | Windows falló; los otros jobs no demostraron un error funcional del provider | Bind TCP sobre puerto UDP reservado; error ambiental/fixture, no fallo del fallback. |
| [#644](https://github.com/JavierGrecco/SOPTRAZ/actions/runs/46297715704) | b8e51d123585b1491a3ece9a038451288d9ad8f2 | **6/6 aprobado** | Windows, macOS, Ubuntu, Race Detector, cinco campañas de fuzz e higiene. Incluye el test Roughtime corregido. |
| [#645](https://github.com/JavierGrecco/SOPTRAZ/actions/runs/46297879093) | 4e04ab1acb8ee5938a16ba5af850f93ce136552d | **6/6 aprobado** | CI post-squash sobre main; confirma que el cambio integrado conserva la matriz verde. |
| [Branch hygiene #73](https://github.com/JavierGrecco/SOPTRAZ/actions/runs/46297879136) | 4e04ab1acb8ee5938a16ba5af850f93ce136552d | Aprobado | La poda automática conservó solo las ramas con commits exclusivos y retiró la rama integrada. |

**Prevención:** no enlazar un listener TCP al número asignado por ListenPacket("udp", "...:0") en Windows. Para probar un agujero UDP, reservar UDP y TCP en listeners independientes; validar explícitamente que el endpoint UDP usado por el proveedor sea el agujero y el endpoint TCP sea el servidor firmado.


## 12. Módulo Desktop Wails: grafo Go incompleto y generación prematura de bindings — 2026-12-03

La incorporación del módulo aislado `desktop/` agregó un workflow propio, con `go vet` y `go test` para Ubuntu, Windows, macOS Apple Silicon y macOS Intel. El primer run de esa matriz falló de la misma manera en las cuatro plataformas; no fue una incompatibilidad de WebKit, GTK, Wails ni una diferencia de API entre sistemas.

**Causa raíz observada en los logs:** desde el módulo anidado `desktop`, `go vet ./...` terminó con `go: updates to go.mod needed; to update it: go mod tidy`. El módulo importaba paquetes internos del núcleo SOPTRAZ, pero su propio manifiesto no expresaba el grafo transitivo requerido por esos imports. Por separado, la fase de generación de bindings de Wails se ejecutó aunque `desktop/` todavía no tenía un archivo Go en su raíz; el generador informó `no Go files`, `0 Services` y `0 Methods`. El paso terminaba con código cero, pero no había generado bindings de una aplicación ejecutable. Ambos problemas eran de preparación/integración del módulo, no un fallo nativo específico de macOS.

**Corrección en el commit `5fada04d8f2c0cc7da4e6896b1eca860a21d44ed`:**
- Completar `desktop/go.mod` con los requisitos del grafo del módulo raíz y combinar los checksums necesarios en `desktop/go.sum`.
- Hacer condicional la generación de bindings: se ejecutará solo cuando exista el entrypoint Go del host Desktop. Hasta entonces el workflow deja una anotación clara y continúa con el análisis y pruebas del adaptador.
- Alinear `desktop/README.md` con el estado real: se valida una fachada de servicio, pero no hay aún host Wails, frontend React/TypeScript ni aplicación empaquetable.

| Run | SHA | Resultado | Lectura |
|---|---|---|---|
| [Desktop CI #2](https://github.com/JavierGrecco/SOPTRAZ/actions/runs/47228256468) | `fe50ddf` | Falló en las cuatro plataformas, en `go vet` | Mismo error de manifiesto Go anidado en Ubuntu, Windows, macOS Apple Silicon e Intel. |
| [CI #1328](https://github.com/JavierGrecco/SOPTRAZ/actions/runs/47228256556) | `fe50ddf` | 7/7 aprobado | El núcleo ya pasaba; esta matriz no incluía la validación independiente del módulo Desktop. |
| [CI #1329](https://github.com/JavierGrecco/SOPTRAZ/actions/runs/47230175553) | `5fada04` | **7/7 aprobado** | Núcleo, cuatro plataformas, Race Detector, fuzzing e higiene. |
| [Desktop CI #3](https://github.com/JavierGrecco/SOPTRAZ/actions/runs/47230175608) | `5fada04` | Tres plataformas aprobaron; macOS Intel seguía en curso al redactar esta actualización | Windows, Ubuntu y macOS Apple Silicon completaron `go vet` y `go test`; no declarar la matriz completa hasta que Intel termine. |

**Prevención:** mantener cada módulo Go anidado con su propio grafo reproducible y checksums; no interpretar una ejecución del generador sin paquetes/servicios detectados como bindings generados. La futura GUI seguirá siendo un entregable separado del adaptador de servicio y deberá añadir pruebas de host, frontend, accesibilidad y empaquetado nativo por plataforma.
