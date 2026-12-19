# Investigación: relación NVMe namespace ↔ IOMedia en macOS

**Fecha:** 2026-12-05  
**Estado:** investigación documental; no implica soporte implementado ni acceso a hardware real.  
**Conclusión:** el SDK permite solicitar Identify Namespace cuando se conoce un NSID distinto de cero, pero la interfaz pública examinada no documenta cómo obtener ese NSID desde cada `IOMedia`. La implementación de SOPTRAZ debe conservar el alcance de controlador hasta encontrar y probar una relación autoritativa.

## Contrato observado en el SDK

Apple documenta `IONVMeSMARTInterface.GetIdentifyData` con la firma:

```c
IOReturn (*GetIdentifyData)(void *interface, void *data, uint32_t inNamespace);
```

La cabecera `NVMeSMARTLibExternal.h` distribuida en el SDK (copia pública de una cabecera con aviso de licencia Apple) describe el buffer como una estructura Identify de dispositivo o namespace y aclara que `inNamespace` es el identificador de namespace o `0` para Identify Controller. El SDK también declara `NVMeIdentifyNamespaceStruct`. Por tanto, la ruta para leer un namespace existe **después** de conocer su NSID; `NSID=0` no devuelve una estructura de namespace.

Referencias:
- [Apple Developer — GetIdentifyData](https://developer.apple.com/documentation/iokit/ionvmesmartinterface/3521168-getidentifydata)
- [Copia pública de NVMeSMARTLibExternal.h (aviso de licencia Apple incluido)](https://gist.github.com/samm-git/d4d7ba9929ff7d2c134251481505f544)
- [Apple Developer — NVMeIdentifyNamespaceStruct](https://apple-docs.everest.mt/docs/iokit/nvmeidentifynamespacestruct)

## Por qué IOMedia y el provider no resuelven el NSID por sí solos

Apple describe `IOMedia` como una abstracción de dispositivo de disco de acceso aleatorio que puede representar medios reales y virtuales, particiones, y superconjuntos como volúmenes RAID. Por eso, la clase `IOMedia`, `Whole=true`, el tamaño o el BSD name no demuestran un SSD físico ni una relación uno-a-uno con un namespace.

El header público de `IOBlockStorageDevice` define una abstracción genérica de protocolo de almacenamiento que reenvía solicitudes al transport driver. No publica en ese contrato una propiedad estándar de NSID por cada IOMedia. Esto no demuestra que ninguna versión/controlador Apple tenga propiedades privadas; significa que no hemos encontrado un contrato público y estable para depender de ellas.

Referencias:
- [Apple Developer — IOMedia](https://developer.apple.com/documentation/kernel/iomedia)
- [Apple Open Source — IOBlockStorageDevice.h](https://github.com/apple-oss-distributions/IOStorageFamily/blob/main/IOBlockStorageDevice.h)
- [Apple IOKit Family Reference — propiedades estándar IOMedia](https://developer.apple.com/library/archive/documentation/DeviceDrivers/Conceptual/IOKitFundamentals/Families_Ref/Families_Ref.html)

## Comparación con una implementación madura: smartmontools

La ruta Darwin de smartmontools ayuda a distinguir selección del provider y selección del namespace:

1. Para un nombre BSD `/dev/diskN` o `diskN`, abre la entrada mediante `IOBSDNameMatching` y recorre padres del plano `IOService` hasta hallar un servicio con `NVMe SMART Capable`.
2. Su objeto `darwin_nvme_device` recibe un parámetro `nsid` separado; al procesar Identify pasa `in.nsid` a `GetIdentifyData`. La clase base almacena el NSID; el recorrido BSD→provider no lo calcula.
3. Su autodetección Darwin construye el objeto con NSID `0`, y el escaneo automático también usa NSID predeterminado `0`. Eso permite acceso al controlador, pero no establece una relación per-IOMedia.

Referencias:
- [smartmontools — os_darwin.cpp, apertura BSD→provider](https://github.com/mirror/smartmontools/blob/master/os_darwin.cpp)
- [smartmontools — os_darwin.cpp, parámetro NSID y GetIdentifyData](https://github.com/mirror/smartmontools/blob/master/os_darwin.cpp)
- [smartmontools — documentación de NSID](https://github.com/smartmontools/smartmontools/blob/main/src/smartd.conf.5.in)

## Qué aclara la especificación NVMe 2.3

La revisión 2.3 del estándar distingue los NSID **no asignados**, **asignados**, **activos** e **inactivos**. Para un controlador, un NSID activo representa un namespace adjunto a ese controlador; uno asignado pero inactivo pertenece al subsistema, pero no está adjunto a ese controlador. La figura de NSID muestra el rango válido 1..NN, mientras que el estado activo depende de la relación de attachment.

El campo `MNAN` puede limitar el máximo número de NSID asignados. Cuando MNAN es cero, el máximo de NSID asignados coincide con NN; si MNAN es distinto de cero, puede ser menor. La especificación incluye el ejemplo de un NN de 1.000.000 con un máximo de 10 NSID asignados. Por eso NN no debe tratarse como el número exacto de namespaces presentes.

Para enumerar los NSID activos, el host puede emitir Identify con `CNS=02h`, que devuelve hasta 1.024 IDs por respuesta y requiere paginar si hay más. Para consultar los descriptores de identidad de un namespace activo, se usa Identify con `CNS=03h`; los tipos incluyen EUI-64, NGUID y Namespace UUID. El estándar también advierte que los NSID pueden cambiar tras un apagado y recomienda usar UUID/NGUID/EUI-64, cuando estén disponibles, para correlacionar el mismo namespace.

La firma pública observada de `GetIdentifyData` sólo expone el parámetro `inNamespace` y no un selector explícito CNS. No debe suponerse que ese callback pueda enumerar CNS=02h o solicitar CNS=03h arbitrario sin encontrar otro contrato Apple documentado y probarlo. Aunque se disponga de la lista activa, todavía faltaría demostrar qué identificador corresponde a cada IOMedia.

Referencia normativa: [NVM Express Base Specification Revision 2.3, secciones 3.2.1.4–3.2.1.6 y 5.2.13.2.2–5.2.13.2.3](https://nvmexpress.org/wp-content/uploads/NVM-Express-Base-Specification-Revision-2.3-2025.08.01-Ratified.pdf).

## La propiedad `IOMedia.UUID` no es un NSID

En PR #142 se incorpora una lectura opcional de esta propiedad como `CFString` tipado. El smoke test expone solo `uuid_present` y `uuid_valid`; nunca registra el valor. Esto permite caracterizar qué objetos `IOMedia` publican el campo en macOS CI, pero no prueba que el UUID de un medio entero sea el UUID de un namespace NVMe.

Apple sí define una propiedad opcional `kIOMediaUUIDKey` (`UUID`) en `IOMedia`: un `OSString` con el UUID persistente del objeto de medio, cuando está disponible. Esto corrige cualquier afirmación demasiado amplia de que `IOMedia` carece de UUID. Sin embargo, **el contrato no define ese valor como NSID, NGUID, EUI-64 ni Namespace UUID de NVMe**.

Hay una razón concreta para no equipararlos: el código abierto de Apple en `IOGUIDPartitionScheme` crea el medio de una partición GPT y asigna a `kIOMediaUUIDKey` el `ent_uuid` de la entrada GPT de esa partición. En ese caso, `IOMedia.UUID` identifica la partición, no el namespace NVMe subyacente. Para medios `Whole=true` no se debe extrapolar la semántica de un medio de partición ni inferir que el UUID procede del namespace.

También debe mantenerse separado el campo `GUID` que algunas familias exponen en el diccionario de características de `IOBlockStorageDevice`: Apple Disk Arbitration lo interpreta como candidato IEEE EUI-64 del dispositivo/provider. Es una propiedad de otra capa y no establece por sí sola la relación entre un NSID y una IOMedia. Que existan ambos valores no demuestra que representen la misma identidad.

El colector de PR #142 ahora lee `IOMedia.UUID` como campo opcional y tipado de `IOMedia`; el smoke test registra únicamente `present` y `valid`, sin publicar el contenido. El valor permanece en memoria dentro de `darwinIOKitStringField` (con `json:"-"` y redacción `String/GoString`) y no entra en el resolver de topología. No alimenta `stable_id`, `PhysicalMedia`, `PhysicalLeaf` ni el enlace namespace↔medio. La propiedad sirve para observar disponibilidad y procedencia, no para atribuir un NSID. Solo un identificador extraído de Identify Namespace y un vínculo común demostrado para el mismo objeto permitirían avanzar esa relación.

Referencias de Apple:
- [`kIOMediaUUIDKey` — Apple Developer](https://developer.apple.com/documentation/kernel/kiomediauuidkey).
- [`IOMedia.h` — propiedad UUID opcional](https://github.com/apple-oss-distributions/IOStorageFamily/blob/main/IOMedia.h).
- [`IOGUIDPartitionScheme.cpp` — asignación del GUID GPT a la propiedad UUID del medio de partición](https://github.com/apple-oss-distributions/IOStorageFamily/blob/main/IOGUIDPartitionScheme.cpp).

## Observación empírica de `NamespaceID` en `IOEmbeddedNVMeBlockDevice`

Volcados públicos de IORegistry muestran la propiedad numérica `NamespaceID` en nodos de clase `IOEmbeddedNVMeBlockDevice`.

- En un MacBook Air M1 con macOS 11.0.1, el nodo `NS_01@1` publica `NamespaceID=1`; bajo ese nodo aparecen `IOBlockStorageDriver` y el `IOMedia` raíz con `Whole=Yes` y `BSD Name=disk0`. El enlace se sigue por las aristas del IORegistry, no por el BSD name: [análisis del MacBook Air M1](https://github.com/ThomasKaiser/Knowledge/blob/master/articles/Exploring_Apple_Silicon_on_MacBookAir10.md#internal-storage) · [volcado](https://github.com/ThomasKaiser/Knowledge/blob/master/media/ioreg-MacBookAir10.txt).
- Un volcado público independiente de iPhone muestra providers `NS_01@1`, `NS_07@7` y `NS_08@8`, con `NamespaceID=1`, `7` y `8`: [volcado IORegistry](https://gist.github.com/rickmark/af82cce3e5e50006b71a783ad818f7de). Es evidencia de esa familia de providers, no prueba de compatibilidad universal en Macs.
- En el ejemplo del MacBook Air, `smartctl` anuncia tres namespaces mientras el volcado publicado muestra un solo provider `IOEmbeddedNVMeBlockDevice` con `NamespaceID`. Por eso la propiedad **no demuestra enumeración completa de namespaces activos**. El mismo volcado muestra `NamespaceUUID=0`, que no debe convertirse en identidad persistente.

Apple no documenta en los headers públicos examinados la clave `NamespaceID` ni un contrato universal para `IOEmbeddedNVMeBlockDevice`. El core de smartmontools construye Identify con `NSID` y `CNS`; `nvme_read_id_ns` solicita `CNS=0` y un NSID no cero. Su backend Darwin pasa `in.nsid` al tercer argumento de `GetIdentifyData`, pero la interfaz Apple no recibe un argumento CNS separado. El header de referencia comenta `nvme_id_ctrl per namespace`, mientras el llamador de Identify Namespace espera `nvme_id_ns`. Es precedente práctico para probar el NSID, no garantía contractual del layout devuelto por Apple. SOPTRAZ valida NSZE/NCAP/NUSE y formato LBA antes de aceptar la respuesta. Ver [firma de Apple](https://developer.apple.com/documentation/iokit/ionvmesmartinterface/3521168-getidentifydata), [backend Darwin](https://github.com/mirror/smartmontools/blob/master/os_darwin.cpp), [declaración](https://github.com/mirror/smartmontools/blob/master/os_darwin.h) y [lecturas CNS/NSID](https://github.com/mirror/smartmontools/blob/master/nvmecmds.cpp).

**Probe experimental de PR #142:** `NamespaceID` se lee como CFNumber opcional solo bajo la clase exacta `IOEmbeddedNVMeBlockDevice`, dentro del recorrido read-only de Physical Stores APFS del destino. Cero, negativos, tipos inesperados y valores mayores que `uint32` quedan inválidos. La asociación se conserva únicamente si el provider tiene exactamente una IOMedia de disco completo; con varios medios se elimina. Antes de llamar a `GetIdentifyData`, exige Identify Controller del mismo `RegistryEntryID` y comprueba `1 <= NSID <= NN`, excluyendo `0xFFFFFFFE` y `0xFFFFFFFF` como NSID individuales. `NN` es una cota numérica, no un NSID: se permite `NN=0xFFFFFFFE` como máximo de campo, aunque el mismo valor esté reservado cuando aparece en el campo NSID; se rechaza `NN=0` y `NN=0xFFFFFFFF`. El lector pasa el NSID observado exacto al mismo provider. El buffer de 4 KiB solo se acepta tras comprobar NSZE/NCAP/NUSE, NLBAF/FLBAS y LBADS; las respuestas incompatibles se descartan. Smoke y reportes exponen solo recuentos, nunca NSID crudo ni NGUID/EUI. No se escanean IDs ni se usa NN para generarlos; no se alimentan `stable_id`, `PhysicalMedia`, `PhysicalLeaf` ni aptitud de rescate.

Esto es evidencia empírica de una familia de providers, no un contrato Apple estable. Hasta probar Macs físicos Intel y Apple Silicon, varios namespaces, APFS multi-store, RAID y reconexión, la cobertura total y la relación namespace↔medio general permanecen incompletas y bloqueadas.


**Referencias para NN y NSID especiales (consulta 2026-12-05):** NVM Express identifica Base Specification 2.4 como revisión vigente, ratificada el 31-07-2026 ([página oficial](https://nvmexpress.org/specification/nvm-express-base-specification/)). La guía SNIA Swordfish NVMe Mapping v1.2.10, tabla 183, lista `0x0`, `0xFFFFFFFE` y `0xFFFFFFFF` como valores especiales del campo NSID ([tabla 183](https://www.snia.org/sites/default/files/technical-work/swordfish/draft/v1.2.10/html/NVMeMapping/Swordfish_v1.2.10_NVMeMappingGuide.html)). Un parche del kernel Linux documenta `0xFFFFFFFE` como máximo permitido para el campo NN ([parche](https://lists.openwall.net/linux-kernel/2019/06/24/704)). La cota NN y los valores especiales del campo NSID se validan por separado.

## Evidencia secundaria: trazas recientes de IONVMeFamily (2026-08)

Una publicación técnica independiente fechada el 25-08-2026 incluye extractos de logs de arranque de macOS generados el 20-08-2026 en un equipo Apple. En la secuencia visible, `IONVMeFamily` informa que obtuvo tres namespaces desde Device Tree; `DetermineNamespaces` registra NSID 1, 2 y 3 con NSTYPE distintos; y `AllocateNodes` junto con `AppleNVMeNamespaceDevice::start` registra la creación/alta de nodos para NSID 2 y 3. En la misma ventana temporal aparecen mensajes APFS para `disk3` con tamaño de bloque y cantidad de bloques. La publicación sirve como evidencia adicional de que el driver Apple procesa varios NSID y crea servicios de namespace diferenciados en versiones recientes de macOS.

**Qué no demuestra:** el extracto no proporciona el árbol IOKit completo ni una identidad estable que vincule cada mensaje de `IONVMeFamily` con un `IOMedia` concreto. La proximidad de timestamps con mensajes APFS no prueba una relación uno-a-uno, y el log no sustituye el `RegistryEntryID`, las aristas del plano IOService ni una propiedad tipada leída directamente del servicio. Tampoco es documentación contractual de Apple ni confirma que los mismos mensajes/clases estén presentes en otros equipos o versiones.

**Decisión:** conservar estos logs únicamente como pista para diseñar un protocolo manual de laboratorio: capturar en el mismo arranque la jerarquía IOService/IORegistry de cada servicio de namespace, sus propiedades tipadas y el `IOMedia` asociado; repetir tras reinicio, hotplug/reconexión y en hardware Intel/Apple Silicon. No analizar texto de Unified Logging para asignar NSID en producción: los mensajes son internos, pueden cambiar, quedar filtrados o no estar disponibles y no constituyen una interfaz estable. No se añade fallback por logs ni se altera el estado de inventario `partial/blocked`.

Fuente secundaria: [extractos de logs de IONVMeFamily y APFS, publicación del 25-08-2026](https://www.haengwoon.dev/posts/260825-troubleshooting-applemac03) (fechas de eventos visibles: 20-08-2026). Ver también [el registro IORegistry del MacBook Air M1 archivado públicamente](https://github.com/robre/ioreg-archive/blob/master/ioreg-MacBookAir10%2C1-A2337-11.2.3.txt), que muestra las clases y relaciones de servicio de un caso anterior; ninguno de estos recursos constituye una matriz de compatibilidad Apple.

## Decisiones para SOPTRAZ

- `NN` en Identify Controller es el **límite superior numérico del rango de NSID válidos**, no un NSID ni una lista/cantidad de namespaces activos. El valor máximo permitido del campo `NN` es `0xFFFFFFFE`. Esto no convierte ese mismo valor en un NSID utilizable: `0xFFFFFFFE` y `0xFFFFFFFF` son valores especiales cuando aparecen en el campo NSID. La implementación permite `NN=0xFFFFFFFE` como cota, pero rechaza esos dos valores como NSID observados; rechaza también `NN=0` y `NN=0xFFFFFFFF`. El máximo de NSID asignados puede ser menor si `MNAN` (Maximum Number of Allowed Namespaces) es distinto de cero. No se debe convertir NN en `NSID=1` ni suponer que todos los valores del rango están asignados o activos.
- No se debe asociar una namespace a una IOMedia comparando únicamente capacidad o tamaño: puede haber namespaces de igual capacidad, metadatos/LBA distintos, capas de partición, multipath, RAID o medios virtuales. Una coincidencia de tamaño es solo una comprobación secundaria, nunca una identidad.
- La captura de PR #142 se mantiene estrictamente controller-scoped: un read por provider, `NSID=0`, fingerprint de controlador en dominio separado y sin asignar NGUID/EUI a BSD names.
- Ni `IOMedia.UUID` ni el `GUID` del provider se deben tratar como NSID: el primero puede ser un GUID de partición GPT y el segundo pertenece a otra capa. Si no aparece una relación exacta, tipada y reproducible entre IOMedia y NSID, el resultado debe permanecer desconocido y bloqueado. No se deben escanear IDs por adivinación ni habilitar recuperación.

## Condiciones para validar y, eventualmente, habilitar identidad de namespace

Antes de considerar válida la relación namespace↔medio y desbloquear el resolver, deben cumplirse todas estas condiciones:

1. Validar en hardware físico que la señal `NamespaceID` de `IOEmbeddedNVMeBlockDevice` es el NSID real y que el enlace al único IOMedia de esa rama se mantiene tras reconexión; para otras clases, exigir una fuente documentada o una relación equivalente demostrada.
2. Rechazar ausencia, duplicidad, ambigüedad, NSID cero, `0xFFFFFFFE`, `0xFFFFFFFF`, relaciones cruzadas entre providers y topología incompleta. Validar el NSID observado contra NN del mismo provider; permitir `NN=0xFFFFFFFE` como cota, sin usar NN para generar IDs. No usar BSD name ni orden de enumeración como sustituto.
3. Confirmar en SSD/controladoras reales que `GetIdentifyData` devuelve una estructura Identify Namespace para ese NSID; validar tamaño/layout y geometría/LBA contra IOMedia como control secundario.
4. Parsear NGUID/EUI solo desde la estructura Identify Namespace correspondiente; validar longitud, bytes reservados, cero, duplicados y alcance del identificador. Mantener el fingerprint namespace en un dominio distinto del fingerprint de controlador.
5. Probar namespaces múltiples, IDs no contiguos, capacidades duplicadas, APFS multi-store, RAID/multipath, bridges, cambios de provider y reconexión. Ejecutar con SSD/controladoras reales en Apple Silicon e Intel.
6. Mantener `PhysicalMedia`, `PhysicalLeaf`, `TopologyComplete` y aptitud de rescate sin completar hasta que el grafo físico completo, la unicidad/estabilidad de identidad y las condiciones de uso/destino hayan pasado pruebas y revisión independiente.

**Estado actual:** PR #142 incorpora Identify Controller (`NSID=0`) y un probe experimental Identify Namespace solo para NSID observados en `IOEmbeddedNVMeBlockDevice` con un IOMedia completo único. El parser valida geometría y formato LBA antes de aceptar NGUID/EUI; no se enumeran todos los namespaces ni se acredita el contrato Apple del buffer. macOS sigue `partial/blocked`; no declara identidad del SSD, no prueba independencia física y no abre discos ni ejecuta ddrescue.
