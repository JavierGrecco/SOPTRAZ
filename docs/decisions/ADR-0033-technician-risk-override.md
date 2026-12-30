# ADR-0033 — Autorización explícita del técnico para continuar bajo riesgo

- Estado: Aceptada como política de producto; integración gradual con los ejecutores.
- Fecha: 2026-12-30
- Relacionado: ADR-0006, ADR-0010, ADR-0012, ADR-0029 y ADR-0032.

## Contexto

Los bloqueos conservadores protegen datos y equipos, pero un técnico responsable debe poder decidir continuar cuando el sistema detecta un riesgo que puede aceptar. Un producto de soporte profesional no debe confundir «no recomendado» con «imposible», ni convertir una heurística incompleta en una prohibición absoluta.

A la vez, una autorización humana no transforma una identidad ambigua en una identidad cierta, no repara un handle roto, no verifica bytes corruptos ni crea un adaptador que no existe. El sistema debe distinguir las barreras de política de las limitaciones técnicas reales.

## Decisión

### 1. Tres resultados distintos, no un único estado «blocked»

- **Advertencia:** la operación puede continuar según su política normal. Se informa el riesgo.
- **Bloqueo anulable por el técnico:** existe un ejecutor SOPTRAZ compatible, el objetivo y el alcance están identificados, pero una precondición de política o una garantía opcional no se cumple. Se habilita «Forzar y continuar (modo técnico)» después de aceptar cada hallazgo, indicar un motivo y escribir una confirmación que identifique acción y objetivo.
- **Límite de capacidad o integridad:** no existe un ejecutor/adaptador para esa operación, el target no puede distinguirse, los bytes/firmas/hashes no coinciden, se perdió la identidad del dispositivo, el sistema operativo rechaza la llamada, o la operación no puede construirse con parámetros tipados. El override no inventa esa capacidad. SOPTRAZ ofrece otro camino soportado o permite registrar una intervención manual fuera del ejecutor, para reanalizar luego el resultado.

### 2. Riesgos que el técnico sí puede aceptar

Siempre que la acción y el objetivo sean inequívocos y exista un ejecutor validado, podrán ser anulables, según la acción:

- No disponer de un respaldo independiente para una operación que el técnico decidió intentar.
- Trabajar con evidencia parcial, incompleta o de baja confianza, dejando esa limitación visible.
- Continuar con un cambio potencialmente disruptivo, sin rollback automático, cuando el impacto y el alcance están descritos.
- Intentar reparación de arranque o servicing cuando la comprobación previa no puede garantizar el éxito, pero el método soportado puede ejecutarse.
- Aceptar que una reparación puede requerir reinicio, dejar un dispositivo sin funcionar o exigir una segunda intervención.
- Continuar con una advertencia de compatibilidad no concluyente, solo cuando la política del sistema operativo y el ejecutor permiten técnicamente la operación.

La lista de hallazgos anulables es explícita y depende de cada acción. No se deriva de un simple interruptor global de forzado.

### 3. Qué no debe hacer un override automático

El override no puede reutilizar una autorización antigua si cambia la acción, el plan, el objetivo, el hash, la identidad física o la lista de hallazgos. Tampoco puede:

- Elegir un disco por número/orden cuando la identidad del medio cambió o no puede relacionarse con la selección.
- Continuar sobre datos cuyo hash/tamaño no coincide o sobre artefactos cuya procedencia autenticada falló.
- Disfrazar un resultado parcial, desconocido o fallido como confirmado.
- Ejecutar comandos arbitrarios, scripts libres, herramientas no verificadas ni paquetes aportados por un bundle.
- Saltarse los parámetros tipados, el alcance de la acción, el aislamiento del origen, las comprobaciones de handle o los límites de capacidad del sistema operativo.
- Forzar desde SOPTRAZ una acción para la que todavía no existe un ejecutor operativo.

Cuando la identidad sea ambigua, la salida para el técnico avanzado es volver a seleccionar el objeto por una identidad física alternativa verificable y generar un plan nuevo. Cuando no exista ejecutor, el técnico conserva su libertad de usar una herramienta externa/procedimiento manual, pero SOPTRAZ lo registra como trabajo externo y no afirma que lo ejecutó o verificó.

### 4. Alcance de una autorización

Cada aceptación deberá quedar vinculada, como mínimo, a:

- Intervención/caso.
- ID y versión de la acción.
- Identidad del objetivo.
- Hash SHA-256 del plan exacto.
- IDs exactos de los hallazgos que el técnico acepta.
- Identidad declarada del técnico.
- Motivo humano de la excepción.
- Confirmación escrita específica de la acción y del objetivo.
- Hora de aprobación y vencimiento corto (máximo cinco minutos).
- Resultado, evidencia posterior y si hubo reinicio.

La autorización es de una sola operación. Cualquier cambio del plan, objetivo o hallazgos obliga a previsualizar y autorizar nuevamente. El permiso no es transferible entre instalaciones, discos, particiones ni ejecuciones.

El evento de concesión approval.risk_override_granted se anexa a la cadena append-only antes de comenzar la operación; el resultado y la verificación se registran en eventos posteriores. Una aprobación no significa que la operación haya tenido éxito.

### 5. Separación de responsabilidades

- El técnico humano puede aceptar riesgos y autorizar acciones dentro de su alcance.
- La IA puede explicar hallazgos, comparar opciones y preparar el plan, pero nunca concede, simula ni escribe la autorización.
- El ejecutor vuelve a validar target y digest inmediatamente antes de escribir.
- El adaptador reporta el resultado real; la UI nunca transforma partial, unknown, failed o not_verified en «correcto».
- El modo Usuario no muestra el override avanzado. El modo Técnico lo muestra con detalle, doble confirmación para borrado/formateo/reinicialización y vista previa de los efectos.

## Consecuencias

- Se adopta la autorización humana como mecanismo de continuidad, no el bloqueo permanente de riesgos que el técnico puede asumir.
- Se elimina el concepto de bloqueo genérico: cada finding debe declarar si es advertencia, anulable o un límite técnico/de integridad.
- La primera entrega de código agrega el contrato portable y el validador puro RiskOverrideAuthorization.ValidateFor, ligado a intervención, acción y versión exacta, objetivo, digest, hallazgos, confirmación y vencimiento.
- El esquema JSON y el catálogo de eventos contemplan approval.risk_override_granted.
- La autorización todavía no está conectada a los ejecutores de acciones, Desktop ni WinPE. El contrato tampoco impide por sí mismo la reutilización: la integración deberá registrar el ID de autorización y rechazar IDs ya consumidos dentro de la transacción durable. Esos caminos no deben presentarse como si ya existiera un botón universal de forzado. La integración deberá ser por acción, con pruebas del ciclo completo y auditoría durable antes de habilitar cada override.
- El tipo de dominio no autentica al técnico ni firma el permiso. El actor autenticado, permisos/roles, persistencia append-only y checkpoints firmados siguen siendo requisitos para modo multiusuario/empresa.
