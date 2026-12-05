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

## Decisiones para SOPTRAZ

- `NN` en Identify Controller establece el **límite superior del rango de NSID válidos** (de 1 a NN); no es un NSID ni una lista/cantidad de namespaces activos. El máximo de NSID asignados puede ser menor si `MNAN` (Maximum Number of Allowed Namespaces) es distinto de cero. No debe convertirse NN en `NSID=1` ni suponerse que todos los valores del rango están asignados o activos.
- No se debe asociar una namespace a una IOMedia comparando únicamente capacidad o tamaño: puede haber namespaces de igual capacidad, metadatos/LBA distintos, capas de partición, multipath, RAID o medios virtuales. Una coincidencia de tamaño es solo una comprobación secundaria, nunca una identidad.
- La captura de PR #142 se mantiene estrictamente controller-scoped: un read por provider, `NSID=0`, fingerprint de controlador en dominio separado y sin asignar NGUID/EUI a BSD names.
- Ni `IOMedia.UUID` ni el `GUID` del provider se deben tratar como NSID: el primero puede ser un GUID de partición GPT y el segundo pertenece a otra capa. Si no aparece una relación exacta, tipada y reproducible entre IOMedia y NSID, el resultado debe permanecer desconocido y bloqueado. No se deben escanear IDs por adivinación ni habilitar recuperación.

## Condiciones para implementar Identify Namespace

Antes de conectar `GetIdentifyData` con un NSID distinto de cero, deben cumplirse todas estas condiciones:

1. Encontrar la fuente real del NSID en una propiedad/API de IOKit documentada o en una relación nativa observada y validada en hardware; debe referirse al mismo provider y a la misma IOMedia de la captura.
2. Rechazar ausencia, duplicidad, ambigüedad, NSID cero, relaciones cruzadas entre providers y topología incompleta. No usar BSD name, orden de enumeración ni `NN` como sustituto.
3. Solicitar Identify Namespace con el NSID comprobado, validar tamaño/layout del SDK y consistencia de campos geométricos contra IOMedia como control secundario.
4. Parsear NGUID/EUI solo desde la estructura Identify Namespace correspondiente; validar longitud, bytes reservados, cero, duplicados y alcance del identificador. Mantener el fingerprint namespace en un dominio distinto del fingerprint de controlador.
5. Probar namespaces múltiples, IDs no contiguos, capacidades duplicadas, APFS multi-store, RAID/multipath, bridges, cambios de provider y reconexión. Ejecutar con SSD/controladoras reales en Apple Silicon e Intel.
6. Mantener `PhysicalMedia`, `PhysicalLeaf`, `TopologyComplete` y aptitud de rescate sin completar hasta que el grafo físico completo, la unicidad/estabilidad de identidad y las condiciones de uso/destino hayan pasado pruebas y revisión independiente.

**Estado actual:** PR #142 solo incorpora Identify Controller. El inventario macOS sigue `partial/blocked`; no declara identidad de SSD, no prueba independencia física y no abre discos ni ejecuta ddrescue.
