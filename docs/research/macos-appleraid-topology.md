# Investigación: topología de AppleRAID en el grafo IOKit

**Fecha:** 2026-12-05  
**Estado:** código Apple de referencia inspeccionado; tests de SOPTRAZ sintéticos. No se realizó una prueba con un Mac que tenga un RAID real.

## Cómo publica Apple los miembros y el medio agregado

El código abierto de Apple para AppleRAID permite reconstruir la orientación esperada de los enlaces del plano IOService:

1. AppleRAIDMember::start(provider) exige que el provider sea IOMedia, lo conserva como arTarget y arranca el servicio de miembro sobre ese medio.
2. AppleRAIDSet hereda de AppleRAIDMember. Por tanto, un set inferior puede ser a su vez miembro de otro set.
3. AppleRAIDSet::addMember(member) llama a this->attach(member): el set queda conectado a cada servicio de miembro que lo compone.
4. AppleRAIDSet::publishSet() crea un nuevo IOMedia agregado y llama a arMedia->attach(this) y registerService().
5. En consecuencia, el recorrido de padres desde un IOMedia agregado puede seguir la cadena IOMedia agregado → AppleRAIDSet → AppleRAIDMember → IOMedia proveedor; un set con varios miembros debe conservar todas las ramas de padres. Para RAID apilado, un AppleRAIDSet inferior puede aparecer como miembro del set superior.

Fuentes de Apple:
- [AppleRAID-Info.plist](https://github.com/apple-oss-distributions/AppleRAID/blob/main/AppleRAID-Info.plist): el personality AppleRAIDMember consume IOMedia con Content Hints RAID.
- [AppleRAIDMember.cpp](https://github.com/apple-oss-distributions/AppleRAID/blob/main/AppleRAIDMember.cpp): start(provider) fija el provider IOMedia.
- [AppleRAIDSet.h](https://github.com/apple-oss-distributions/AppleRAID/blob/main/AppleRAIDSet.h): AppleRAIDSet hereda de AppleRAIDMember y conserva un array de miembros.
- [AppleRAIDSet.cpp](https://github.com/apple-oss-distributions/AppleRAID/blob/main/AppleRAIDSet.cpp): añade los miembros y publica el IOMedia agregado.
- [AppleRAID.cpp](https://github.com/apple-oss-distributions/AppleRAID/blob/main/AppleRAID.cpp): crea y registra sets Stripe, Mirror, Concat y grupos LVM.

## Clases que debe conservar la proyección

No basta con aceptar solamente el nombre abstracto AppleRAIDSet: los objetos concretos aparecen como:

- AppleRAIDMember
- AppleRAIDConcatSet
- AppleRAIDMirrorSet
- AppleRAIDStripeSet
- AppleLVMGroup

AppleLVMVolume deriva de IOMedia y se reconoce por `IOObjectConformsTo(..., "IOMedia")`, aunque su clase concreta sea distinta. `AppleLVMGroup::publishVolume` lo inicializa con `isWhole=true`, publica `kIOMediaUUIDKey` y `AppleLVMIsLogicalVolume=true`, y ejecuta `lv->attach(this)`; no publica una lista de extents ni el conjunto de miembros físicos usado por ese volumen. Por tanto, `Whole=true` no lo convierte en medio físico y la ascendencia `AppleLVMVolume → AppleLVMGroup → miembros` **no demuestra qué miembros contienen extents de ese volumen lógico**. `AppleLVMVolume::addExtent` conserva el índice del miembro dentro del objeto de kernel, pero el mapa sigue fuera de las propiedades directas del servicio. El runtime mantiene esa relación como desconocida y emite `darwin_applelvm_extent_mapping_unavailable`; no promueve el volumen lógico ni el grupo a `PhysicalLeaf`. Ver [AppleLVMVolume.h](https://github.com/apple-oss-distributions/AppleRAID/blob/main/AppleLVMVolume.h), [AppleLVMVolume.cpp](https://github.com/apple-oss-distributions/AppleRAID/blob/main/AppleLVMVolume.cpp) y [AppleLVMGroup.cpp](https://github.com/apple-oss-distributions/AppleRAID/blob/main/AppleLVMGroup.cpp).

En PR #142 se añadió esta familia de clases al whitelist estructural de macOS. La proyección conserva enlaces múltiples, miembros intermedios y sets apilados; no decide si cada padre AppleRAID es miembro de datos o spare. Las regresiones AppleLVM verifican que el volumen lógico entra como IOMedia y conserva `Whole=true` y su padre AppleLVMGroup, pero no afirman que todos los miembros del grupo contengan extents de ese volumen. Los tests validan la estructura y los bloqueos de seguridad, no el backing físico exacto.

**Alcance de esos tests:** las fixtures prueban la lógica del grafo, la aceptación de AppleLVMVolume como IOMedia y el fail-closed ante roles/extents desconocidos. No prueban la relación exacta entre un volumen LVM y sus medios físicos, ni que todas las versiones de macOS publiquen la misma topología. Falta laboratorio real.

## Por qué la ascendencia no acredita el backing exacto

La inspección del código fuente de Apple añade dos límites semánticos que el árbol de padres IOKit no puede resolver por sí solo:

- **AppleRAID:** `AppleRAIDSet::addMember` y `AppleRAIDSet::addSpare` ejecutan ambos `this->attach(member)`; el enlace de padres no codifica el rol. Hay una fuente parcial de evidencia sin UserClient: para sets con cabecera v2, `AppleRAIDSet::initWithHeader` publica `AppleRAID-Members` en el propio servicio, y `AppleRAIDMember::readRAIDHeader` publica `AppleRAID-MemberUUID` y `AppleRAID-SetUUID`. El colector compara el roster CFArray<CFString> contra los UUID de los servicios miembro y conserva solo contadores (rosters completos, slots esperados/contrastados y padres adicionales sin clasificar). No presupone que esos padres extra sean spares, y los sets legacy, UUID ausentes/duplicados o roster incompleto siguen sin verificarse. `AppleRAID-MemberStatus` no se usa para clasificar spares: Apple puede fijar el estado inicial antes de activar el indicador interno de miembro RAID.
- **AppleLVM:** `AppleLVMVolume::addExtent` conserva `lvMemberIndex` en cada extent, y `hasExtentsOnMember` comprueba qué extents pertenecen a un miembro. La ascendencia `AppleLVMVolume → AppleLVMGroup` solo muestra el grupo y sus miembros, no el mapa de extents de cada volumen. Contar todos los miembros del grupo como backing de cada volumen lógico puede sobreestimar los medios realmente usados.

Por ello, esas ramas son **candidatos posibles de backing**, no una atribución exacta. El runtime informa `darwin_appleraid_member_roles_unresolved` y/o `darwin_applelvm_extent_mapping_unavailable` y conserva `TopologyComplete=false`. No consulta el UserClient exclusivo, no desmonta ni pausa ningún set y no habilita rescate ni GNU ddrescue.

Fuentes de Apple: [AppleRAIDSet.cpp](https://github.com/apple-opensource/AppleRAID/blob/master/AppleRAIDSet.cpp) (`addMember`, `addSpare`, `getSetProperties`), [AppleLVMVolume.cpp](https://github.com/apple-opensource/AppleRAID/blob/master/AppleLVMVolume.cpp) (`addExtent`, `hasExtentsOnMember`) y [AppleLVMGroup.cpp](https://github.com/apple-opensource/AppleRAID/blob/master/AppleLVMGroup.cpp) (`publishVolume`).

## Qué puede observarse sin AppleRAIDUserClient

La inspección del código fuente de Apple permite leer, mediante `IORegistryEntryCreateCFProperty`, el roster v2 `AppleRAID-Members` y los UUID publicados en los servicios miembro. SOPTRAZ añade esa captura read-only con validación estricta de `CFArray<CFString>` y `CFString`. El reporte conserva exclusivamente cantidades: listas presentes/válidas, rosters completos, miembros esperados/contrastados y padres adicionales no clasificados. Los UUID crudos permanecen en memoria y se redactan en `String`/`GoString` y logs.

Esta evidencia no convierte un padre adicional en spare, no repara un roster legacy sin lista v2 y no acredita identidad de hardware. Los findings siguen bloqueando el backing exacto hasta que la proyección trate con seguridad las ramas no pertenecientes a datos y exista validación física de laboratorio.

## Por qué no se consulta AppleRAIDUserClient en el diagnóstico rutinario

El código abierto contiene una biblioteca de usuario que declara AppleRAIDGetListOfSets, AppleRAIDGetSetProperties, AppleRAIDGetMemberProperties y AppleLVMGetVolumeExtents. Sin embargo, su ruta de consulta abre el servicio AppleRAID con IOServiceOpen y después invoca kAppleRAIDClientOpen. En el kernel, openController() llama a ucController->open(this) y devuelve kIOReturnExclusiveAccess cuando no puede obtener la apertura; el helper de Apple reintenta hasta 60 segundos.

`AppleLVMGroup::publishVolume` solo expone en el objeto IOKit el UUID de `IOMedia`, la marca `AppleLVMIsLogicalVolume` y el atributo de automontaje (además de datos de arranque); no publica `AppleRAIDExtentOnDisk` ni la relación volumen→miembro. `AppleLVMGroup::getSetProperties` añade contadores agregados del grupo, no el mapa de cada volumen. `AppleLVMVolume::getVolumeProperties` y `AppleRAID::getVolumeExtents` aparecen en `AppleRAID.cpp` detrás de `#ifdef RADAR23262902`; el árbol público consultado no contiene una definición de ese macro, por lo que no se asume que esos handlers estén habilitados en una versión concreta de macOS. La biblioteca cliente y la tabla de métodos sí muestran que, cuando la ruta existe, se accede mediante el mismo AppleRAIDUserClient y la apertura del controlador que SOPTRAZ evita. Apple además documenta el estado de miembros, pero el estado inicial de spare puede no quedar reflejado en la propiedad de servicio porque se asigna antes de marcar el objeto como miembro RAID.

Que las declaraciones existan en el código fuente de Apple tampoco garantiza que sean una API pública estable del SDK de macOS.

Fuentes:
- [AppleRAIDSet.cpp](https://github.com/apple-oss-distributions/AppleRAID/blob/main/AppleRAIDSet.cpp): publicación del roster v2 `AppleRAID-Members`.
- [AppleRAIDMember.cpp](https://github.com/apple-oss-distributions/AppleRAID/blob/main/AppleRAIDMember.cpp): UUID y estado publicados por el servicio miembro.
- [AppleRAIDUserLib.h](https://github.com/apple-oss-distributions/AppleRAID/blob/main/AppleRAIDUserLib.h): claves y declaraciones RAID/LVM.
- [AppleRAIDUserLib.c](https://github.com/apple-oss-distributions/AppleRAID/blob/main/AppleRAIDUserLib.c): apertura del controlador y llamadas de consulta.
- [AppleLVMGroup.cpp](https://github.com/apple-oss-distributions/AppleRAID/blob/main/AppleLVMGroup.cpp): `publishVolume` y `getSetProperties`; marcador/UUID y contadores agregados, no extents por volumen.
- [AppleRAID.cpp](https://github.com/apple-oss-distributions/AppleRAID/blob/main/AppleRAID.cpp): handlers `getVolumeProperties`/`getVolumeExtents` condicionados por `RADAR23262902`.
- [AppleRAIDUserClient.h](https://github.com/apple-oss-distributions/AppleRAID/blob/main/AppleRAIDUserClient.h): tabla de métodos del UserClient.

## Pruebas requeridas antes de declarar soporte RAID macOS

- Stripe, Mirror y Concat de dos o más discos físicos.
- RAID degradado, miembro ausente, spare y set offline.
- RAID apilado (un set que sea miembro de otro set).
- APFS sobre un set RAID y APFS con varios Physical Stores.
- AppleLVMGroup/AppleLVMVolume: hay fixtures de grafo para el recorrido estructural y para bloquear el backing exacto mientras no exista un mapa de extents por volumen; falta confirmar esa relación en un Mac con AppleRAID/LVM real.
- Hotplug/reconexión, cambio de orden BSD y cambios de RegistryEntryID.
- Identidades duplicadas, ausentes o inestables y ramas IOKit truncadas.

Hasta completar esas pruebas, una rama RAID no resuelta debe mantener TopologyComplete=false, PhysicalMedia sin completar y la evaluación blocked. No se debe abrir el UserClient exclusivo, desmontar, pausar el RAID ni activar recuperación/ddrescue como parte del inventario.
