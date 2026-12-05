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

AppleLVMVolume deriva de IOMedia, por lo que se captura mediante `IOObjectConformsTo(..., "IOMedia")` aunque su clase concreta no esté en la whitelist de providers. El código Apple de `AppleLVMGroup::publishVolume` inicializa el volumen lógico con `isWhole=true`, fija `AppleLVMIsLogicalVolume=true` y ejecuta `lv->attach(this)`; por eso una propiedad `Whole=true` tampoco lo convierte en medio físico. El camino de backing es `AppleLVMVolume (IOMedia) → AppleLVMGroup → AppleRAIDMember → IOMedia` y puede contener ramas de múltiples miembros/extents. SOPTRAZ debe conservar esa arista como estructura intermedia, seguir todos los miembros y no promover el volumen lógico ni el grupo a `PhysicalLeaf`. Ver [AppleLVMVolume.h](https://github.com/apple-opensource/AppleRAID/blob/master/AppleLVMVolume.h) y [AppleLVMGroup.cpp](https://github.com/apple-opensource/AppleRAID/blob/master/AppleLVMGroup.cpp).

En PR #142 se añadió esta familia de clases al whitelist estructural de macOS. La proyección preserva los enlaces múltiples del set y los eslabones AppleRAIDMember → IOMedia; el resolver solo convierte en PhysicalMedia los medios que superan las puertas existentes de identidad verificada. Los tests cubren miembros intermedios, dos miembros, un set apilado sobre otro y el rechazo de un medio RAID sintético como disco físico único. La regresión añadida para AppleLVMVolume confirma que la clase entra como IOMedia, conserva `Whole=true` y su padre AppleLVMGroup, recorre todos los miembros de backing y continúa bloqueada sin hojas físicas con identidad verificada.

**Alcance de esos tests:** las fixtures prueban la lógica del grafo y la política fail-closed. No prueban que todas las versiones de macOS, niveles RAID, estados degradados o controladoras publiquen exactamente la misma topología IOKit. Falta smoke de hardware real.

## Por qué no se consulta AppleRAIDUserClient en el diagnóstico rutinario

El código abierto contiene una biblioteca de usuario y declara AppleRAIDGetListOfSets, AppleRAIDGetSetProperties y AppleRAIDGetMemberProperties, además de la propiedad AppleRAID-Members. Sin embargo, la biblioteca abre el servicio AppleRAID con IOServiceOpen y después invoca kAppleRAIDClientOpen. En el kernel, openController() llama a ucController->open(this) y devuelve kIOReturnExclusiveAccess cuando no puede obtener la apertura. El helper de Apple reintenta hasta 60 segundos ante ese estado.

Aunque las operaciones GetListOfSets/GetSetProperties/GetMemberProperties devuelven propiedades, el camino completo adquiere una apertura exclusiva del controlador y puede esperar. Además, que las declaraciones estén en el código fuente de Apple no garantiza que formen una API pública estable del SDK de macOS. SOPTRAZ no invoca actualmente esa biblioteca ni el UserClient.

Fuentes:
- [AppleRAIDUserLib.h](https://github.com/apple-oss-distributions/AppleRAID/blob/main/AppleRAIDUserLib.h): claves y declaraciones de consulta.
- [AppleRAIDUserLib.c](https://github.com/apple-oss-distributions/AppleRAID/blob/main/AppleRAIDUserLib.c): apertura del controlador, reintento y llamadas de lectura.
- [AppleRAIDUserClient.cpp](https://github.com/apple-oss-distributions/AppleRAID/blob/main/AppleRAIDUserClient.cpp): openController() y métodos externos de consulta.
- [AppleRAIDUserClient.h](https://github.com/apple-oss-distributions/AppleRAID/blob/main/AppleRAIDUserClient.h): tabla de métodos del UserClient.

## Pruebas requeridas antes de declarar soporte RAID macOS

- Stripe, Mirror y Concat de dos o más discos físicos.
- RAID degradado, miembro ausente, spare y set offline.
- RAID apilado (un set que sea miembro de otro set).
- APFS sobre un set RAID y APFS con varios Physical Stores.
- AppleLVMGroup/AppleLVMVolume: hay fixtures de grafo que verifican el recorrido lógico→grupo→miembros→IOMedia y el rechazo de promoción física; falta confirmar la topología exacta en un Mac con AppleRAID/LVM real.
- Hotplug/reconexión, cambio de orden BSD y cambios de RegistryEntryID.
- Identidades duplicadas, ausentes o inestables y ramas IOKit truncadas.

Hasta completar esas pruebas, una rama RAID no resuelta debe mantener TopologyComplete=false, PhysicalMedia sin completar y la evaluación blocked. No se debe abrir el UserClient exclusivo, desmontar, pausar el RAID ni activar recuperación/ddrescue como parte del inventario.
