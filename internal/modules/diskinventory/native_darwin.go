//go:build darwin

package diskinventory

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/sys/unix"
)

const maxDarwinMountEntries = 4096

type darwinMountInfo struct {
	Filesystem string
	MountPoint string
	Source     string
	ReadOnly   bool
}

type darwinInventoryIO interface {
	StatBlock(string) (uint64, bool, error)
	EvalSymlinks(string) (string, error)
	IsDir(string) (bool, error)
	ReadMounts() ([]darwinMountInfo, bool, error)
}

type osDarwinInventoryIO struct{}

func (osDarwinInventoryIO) StatBlock(path string) (uint64, bool, error) {
	var stat unix.Stat_t
	if err := unix.Stat(path, &stat); err != nil {
		return 0, false, err
	}
	return uint64(stat.Rdev), stat.Mode&unix.S_IFMT == unix.S_IFBLK, nil
}

func (osDarwinInventoryIO) EvalSymlinks(path string) (string, error) {
	return filepath.EvalSymlinks(path)
}

func (osDarwinInventoryIO) IsDir(path string) (bool, error) {
	info, err := os.Stat(path)
	if err != nil {
		return false, err
	}
	return info.IsDir(), nil
}

func (osDarwinInventoryIO) ReadMounts() ([]darwinMountInfo, bool, error) {
	count, err := unix.Getfsstat(nil, unix.MNT_NOWAIT)
	if err != nil {
		return nil, false, fmt.Errorf("getfsstat count: %w", err)
	}
	if count <= 0 {
		return []darwinMountInfo{}, false, nil
	}
	if count > maxDarwinMountEntries {
		return nil, false, fmt.Errorf("getfsstat returned %d mount entries; limit is %d", count, maxDarwinMountEntries)
	}

	buffer := make([]unix.Statfs_t, count+1)
	written, err := unix.Getfsstat(buffer, unix.MNT_NOWAIT)
	if err != nil {
		return nil, false, fmt.Errorf("getfsstat entries: %w", err)
	}
	if written < 0 || written > len(buffer) {
		return nil, false, errors.New("getfsstat returned an invalid entry count")
	}
	afterCount, countErr := unix.Getfsstat(nil, unix.MNT_NOWAIT)
	complete := countErr == nil && afterCount == written && written == count
	if countErr != nil || afterCount > maxDarwinMountEntries {
		complete = false
	}

	mounts := make([]darwinMountInfo, 0, written)
	for _, entry := range buffer[:written] {
		filesystem := strings.TrimSpace(unix.ByteSliceToString(entry.Fstypename[:]))
		mountPoint := unix.ByteSliceToString(entry.Mntonname[:])
		mountSource := unix.ByteSliceToString(entry.Mntfromname[:])
		if filesystem == "" || mountPoint == "" || !filepath.IsAbs(mountPoint) || mountSource == "" {
			complete = false
			continue
		}
		mounts = append(mounts, darwinMountInfo{
			Filesystem: filesystem,
			MountPoint: filepath.Clean(mountPoint),
			Source:     mountSource,
			ReadOnly:   entry.Flags&unix.MNT_RDONLY != 0,
		})
	}
	if len(mounts) != written {
		complete = false
	}
	return mounts, complete, nil
}

type darwinAPFSStoreGraphInspector interface {
	InspectAPFSStoreGraph(context.Context, string) (darwinAPFSStoreGraphSummary, error)
}

type darwinSource struct {
	io       darwinInventoryIO
	registry darwinRegistryMountInspector
}

func NewNativeSource() Source {
	return darwinSource{io: osDarwinInventoryIO{}, registry: darwinNativeRegistryInspector{}}
}

func nvmeMediaCount(observations []darwinNVMeControllerIdentityObservation) int {
	total := 0
	for _, observation := range observations {
		total += observation.MediaCount
	}
	return total
}

func nvmeMaximumValidNamespaceID(observations []darwinNVMeControllerIdentityObservation) uint32 {
	var maximum uint32
	for _, observation := range observations {
		if observation.MaximumValidNamespaceID > maximum {
			maximum = observation.MaximumValidNamespaceID
		}
	}
	return maximum
}

func (source darwinSource) Inspect(ctx context.Context, sourcePath, destinationPath string) (Snapshot, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return Snapshot{}, err
	}
	if source.io == nil || !filepath.IsAbs(sourcePath) || !filepath.IsAbs(destinationPath) {
		return Snapshot{}, ErrInvalidInput
	}

	sourceRdev, sourceIsBlock, err := source.io.StatBlock(sourcePath)
	if err != nil {
		return Snapshot{}, fmt.Errorf("%w: source device could not be inspected", ErrInvalidInput)
	}
	if !sourceIsBlock {
		return Snapshot{}, ErrNotBlockDevice
	}
	if err := ctx.Err(); err != nil {
		return Snapshot{}, err
	}

	resolvedDestination, err := source.io.EvalSymlinks(destinationPath)
	if err != nil {
		return Snapshot{}, fmt.Errorf("%w: destination path could not be resolved", ErrInvalidInput)
	}
	isDirectory, err := source.io.IsDir(resolvedDestination)
	if err != nil || !isDirectory {
		return Snapshot{}, fmt.Errorf("%w: destination must be an existing directory", ErrInvalidInput)
	}

	snapshot := Snapshot{
		CollectionStatus: CollectionPartial,
		Source: SourceDevice{
			Name:          filepath.Base(sourcePath),
			PhysicalMedia: []PhysicalDevice{},
		},
		Destination: DestinationVolume{
			PhysicalMedia: []PhysicalDevice{},
		},
		TopologyComplete:        false,
		SourceWholePhysicalDisk: false,
		DestinationLocalBlockFS: false,
		SourceUseCheckComplete:  false,
		Findings: []Finding{{
			Code:     "darwin_physical_topology_unresolved",
			Severity: "blocker",
			Message:  "macOS obtuvo datos de montaje, pero todavía no resuelve el grafo físico APFS/RAID hasta todos los medios de hardware.",
		}},
	}

	if err := ctx.Err(); err != nil {
		return Snapshot{}, err
	}
	mounts, mountListComplete, mountErr := source.io.ReadMounts()
	if mountErr != nil {
		snapshot.Findings = append(snapshot.Findings, Finding{
			Code:     "darwin_mount_table_unavailable",
			Severity: "blocker",
			Message:  "No se pudo enumerar de forma fiable la tabla de sistemas de archivos montados de macOS.",
		})
		return snapshot, nil
	}
	if !mountListComplete {
		snapshot.Findings = append(snapshot.Findings, Finding{
			Code:     "darwin_mount_table_incomplete",
			Severity: "blocker",
			Message:  "La tabla de montajes cambió durante la consulta o excedió los límites de enumeración.",
		})
	}

	mount, found, ambiguous := selectDarwinDestinationMount(mounts, resolvedDestination)
	if ambiguous {
		snapshot.Findings = append(snapshot.Findings, Finding{
			Code:     "darwin_destination_mount_ambiguous",
			Severity: "blocker",
			Message:  "Más de una entrada de montaje coincide con el directorio de destino y no se puede elegir una fuente inequívoca.",
		})
		return snapshot, nil
	}
	if !found {
		snapshot.Findings = append(snapshot.Findings, Finding{
			Code:     "darwin_destination_mount_unresolved",
			Severity: "blocker",
			Message:  "No se pudo relacionar el directorio de destino con una entrada de montaje de macOS.",
		})
		return snapshot, nil
	}

	snapshot.Destination.Filesystem = mount.Filesystem
	snapshot.Destination.ReadOnly = mount.ReadOnly
	snapshot.Destination.ReadOnlyKnown = true
	snapshot.DestinationLocalBlockFS = isDarwinLocalBlockMount(mount)

	// Only positive, device-scoped ATA WWN matches can establish observed
	// overlap. A missing/different fingerprint never proves independence.
	var destinationATAIdentityObservations []darwinATAIdentityObservation
	var destinationNVMeControllerIdentityObservations []darwinNVMeControllerIdentityObservation

	if strings.EqualFold(mount.Filesystem, "apfs") {
		enumerator, available := source.registry.(darwinAPFSStoreEnumerator)
		if !available {
			snapshot.Findings = append(snapshot.Findings, Finding{
				Code:     "darwin_apfs_store_enumerator_unavailable",
				Severity: "blocker",
				Message:  "El volumen destino usa APFS, pero el enumerador nativo de Physical Stores no está disponible.",
			})
		} else if volumeBSDName, valid := darwinBSDNameFromDevicePath(mount.Source); !valid {
			snapshot.Findings = append(snapshot.Findings, Finding{
				Code:     "darwin_apfs_volume_name_invalid",
				Severity: "blocker",
				Message:  "La fuente BSD del volumen APFS no se pudo validar para enumerar sus Physical Stores.",
			})
		} else {
			stores, isAPFSVolume, complete, storesErr := enumerator.PhysicalStoresForBSDName(ctx, volumeBSDName)
			if errors.Is(storesErr, context.Canceled) || errors.Is(storesErr, context.DeadlineExceeded) {
				return Snapshot{}, storesErr
			}
			switch {
			case storesErr != nil:
				snapshot.Findings = append(snapshot.Findings, Finding{
					Code:     "darwin_apfs_store_enumeration_failed",
					Severity: "blocker",
					Message:  "IOKit no pudo enumerar todos los Physical Stores del contenedor APFS destino.",
				})
			case !complete || !isAPFSVolume || len(stores) == 0:
				snapshot.Findings = append(snapshot.Findings, Finding{
					Code:     "darwin_apfs_store_enumeration_incomplete",
					Severity: "blocker",
					Message:  "La fuente APFS no produjo una lista completa y verificable de Physical Stores.",
				})
			default:
				message := fmt.Sprintf("IOKit enumeró %d Physical Stores APFS; todavía falta resolver cada Store/RAID hasta sus medios físicos e identidades de hardware.", len(stores))
				if graphInspector, supportsGraphInspection := source.registry.(darwinAPFSStoreGraphInspector); supportsGraphInspection {
					var inspected, inspectionComplete, graphComplete, rootPropertiesValid, providersResolved int
					var nodeCount, mediaNodeCount, driverCount, resolvedDriverCount, providerCount int
					var appleRAIDSetCount, appleLVMGroupCount, appleLVMVolumeCount int
					var raidRosterSummary darwinRAIDRosterSummary
					var projectedStores, projectedNodeCount, projectedEdgeCount int
					var ataTargetDiscoveryStores, ataIdentifyTargetCount int
					var discoveredATAIdentifyTargets []darwinATAIdentifyTarget
					var nvmeTargetDiscoveryStores, nvmeIdentifyTargetCount int
					var discoveredNVMeIdentifyTargets []darwinNVMeIdentifyTarget
					var identityCapture darwinATAIdentityCaptureSummary
					var identityCaptureAttempted bool
					var identityCaptureComplete bool
					for _, storeName := range stores {
						if contextErr := ctx.Err(); contextErr != nil {
							return Snapshot{}, contextErr
						}
						observation, inspectErr := graphInspector.InspectAPFSStoreGraph(ctx, storeName)
						if errors.Is(inspectErr, context.Canceled) || errors.Is(inspectErr, context.DeadlineExceeded) {
							return Snapshot{}, inspectErr
						}
						if inspectErr != nil {
							continue
						}
						inspected++
						nodeCount += observation.NodeCount
						mediaNodeCount += observation.MediaNodeCount
						driverCount += observation.DriverCount
						resolvedDriverCount += observation.ResolvedDriverCount
						providerCount += observation.ProviderCount
						appleRAIDSetCount += observation.AppleRAIDSetCount
						appleLVMGroupCount += observation.AppleLVMGroupCount
						appleLVMVolumeCount += observation.AppleLVMVolumeCount
						raidRosterSummary.add(observation.RAIDRoster)
						if observation.Complete {
							inspectionComplete++
						}
						if observation.GraphComplete {
							graphComplete++
						}
						if observation.RootMediaPropertiesValid {
							rootPropertiesValid++
						}
						if observation.ProvidersResolved {
							providersResolved++
						}
						if observation.StorageProjectionComplete {
							projectedStores++
						}
						projectedNodeCount += observation.ProjectedNodeCount
						projectedEdgeCount += observation.ProjectedEdgeCount
						if observation.ATAIdentifyTargetDiscoveryComplete {
							ataTargetDiscoveryStores++
						}
						ataIdentifyTargetCount += observation.ATAIdentifyTargetCount
						discoveredATAIdentifyTargets = append(
							discoveredATAIdentifyTargets, observation.ATAIdentifyTargets...,
						)
						// Retain compatibility with injected inspectors used by
						// tests; the native inspector returns targets, not reads.
						destinationATAIdentityObservations = append(
							destinationATAIdentityObservations, observation.ATAIdentityObservations...,
						)
						if observation.NVMeIdentifyTargetDiscoveryComplete {
							nvmeTargetDiscoveryStores++
						}
						nvmeIdentifyTargetCount += observation.NVMeIdentifyTargetCount
						discoveredNVMeIdentifyTargets = append(
							discoveredNVMeIdentifyTargets, observation.NVMeIdentifyTargets...,
						)
					}
					uniqueATAIdentifyTargets, deduplicateErr := deduplicateDarwinATAIdentifyTargets(discoveredATAIdentifyTargets)
					if deduplicateErr != nil {
						snapshot.Findings = append(snapshot.Findings, Finding{
							Code:     "darwin_apfs_ata_identity_targets_ambiguous",
							Severity: "blocker",
							Message:  "Los grafos APFS produjeron candidatos ATA incompatibles para el mismo objeto IOKit; se omitió la captura de identidad.",
						})
					} else if len(uniqueATAIdentifyTargets) > 0 {
						capturer, available := source.registry.(darwinATAIdentityCaptureInspector)
						if !available {
							snapshot.Findings = append(snapshot.Findings, Finding{
								Code:     "darwin_apfs_ata_identity_capture_unavailable",
								Severity: "blocker",
								Message:  "Se encontraron candidatos ATA en los Physical Stores APFS, pero no está disponible el capturador fijado al provider.",
							})
						} else {
							identityCaptureAttempted = true
							var captureErr error
							identityCapture, captureErr = capturer.CaptureATAIdentityTargets(ctx, uniqueATAIdentifyTargets)
							if errors.Is(captureErr, context.Canceled) || errors.Is(captureErr, context.DeadlineExceeded) {
								return Snapshot{}, captureErr
							}
							if captureErr != nil {
								snapshot.Findings = append(snapshot.Findings, Finding{
									Code:     "darwin_apfs_ata_identity_capture_failed",
									Severity: "blocker",
									Message:  "No se pudo completar la captura agregada ATA IDENTIFY de los medios observados en los Physical Stores APFS.",
								})
							} else {
								identityCaptureComplete = identityCapture.CaptureComplete
								destinationATAIdentityObservations = append(
									destinationATAIdentityObservations, identityCapture.Observations...,
								)
							}
						}
					}

					if nvmeTargetDiscoveryStores != len(stores) {
						snapshot.Findings = append(snapshot.Findings, Finding{
							Code:     "darwin_apfs_nvme_controller_target_discovery_incomplete",
							Severity: "blocker",
							Message:  "No se pudo completar la clasificación de candidatos NVMe en todos los grafos Physical Store APFS.",
						})
					}
					uniqueNVMeIdentifyTargets, nvmeDeduplicateErr := deduplicateDarwinNVMeIdentifyTargets(discoveredNVMeIdentifyTargets)
					if nvmeDeduplicateErr != nil {
						snapshot.Findings = append(snapshot.Findings, Finding{
							Code:     "darwin_apfs_nvme_controller_targets_ambiguous",
							Severity: "blocker",
							Message:  "Los grafos APFS relacionaron una IOMedia con providers NVMe incompatibles; se omitió la correlación de controlador.",
						})
					} else if len(uniqueNVMeIdentifyTargets) > 0 {
						capturer, available := source.registry.(darwinNVMeControllerIdentityCaptureInspector)
						if !available {
							snapshot.Findings = append(snapshot.Findings, Finding{
								Code:     "darwin_apfs_nvme_controller_capture_unavailable",
								Severity: "blocker",
								Message:  "Se detectaron providers NVMe SMART Capable, pero el capturador controller Identify fijado al provider no está disponible.",
							})
						} else {
							capture, captureErr := capturer.CaptureNVMeControllerIdentityTargets(ctx, uniqueNVMeIdentifyTargets)
							if errors.Is(captureErr, context.Canceled) || errors.Is(captureErr, context.DeadlineExceeded) {
								return Snapshot{}, captureErr
							}
							if captureErr != nil {
								snapshot.Findings = append(snapshot.Findings, Finding{
									Code:     "darwin_apfs_nvme_controller_capture_failed",
									Severity: "blocker",
									Message:  "No se pudo completar la captura NVMe Identify Controller agregada de los providers en los Physical Stores APFS.",
								})
							} else {
								destinationNVMeControllerIdentityObservations = append(
									destinationNVMeControllerIdentityObservations, capture.Observations...,
								)
								maximumValidNSID := nvmeMaximumValidNamespaceID(capture.Observations)
								snapshot.Findings = append(snapshot.Findings, Finding{
									Code:     "darwin_apfs_nvme_controller_identity_observed",
									Severity: "blocker",
									Message: fmt.Sprintf(
										"Se capturó Identify Controller de %d provider(s) NVMe (candidatos=%d, lecturas=%d, fallidas=%d, malformadas=%d, fingerprints de controlador=%d, IOMedia asociadas=%d, IOMedia con NamespaceID observado=%d, sin NamespaceID válido=%d, mayor límite superior de NSID válidos (NN) observado=%d). La propiedad solo se acepta en IOEmbeddedNVMeBlockDevice con un único IOMedia completo; es evidencia empírica, no enumeración de namespaces ni contrato público universal. NN tampoco enumera namespaces activos. La lectura experimental de Identify Namespace usa solo NSID observado en un provider admitido con un IOMedia único y valida el layout antes de aceptar NGUID/EUI. La huella solo correlaciona el controlador; no identifica un SSD ni prueba independencia física, y no se promueve a PhysicalMedia.",
										capture.ControllerCount, nvmeIdentifyTargetCount,
										capture.ReadSucceededCount, capture.ReadFailedCount,
										capture.MalformedCount, capture.IdentityAvailableCount,
										nvmeMediaCount(capture.Observations),
										capture.NamespaceIDObservedMediaCount, capture.NamespaceIDUnobservedMediaCount,
										maximumValidNSID,
									),
								})
								namespaceIDCandidateCount := 0
								for _, target := range uniqueNVMeIdentifyTargets {
									if len(target.Media) == 1 && target.Media[0].NamespaceID.Valid {
										namespaceIDCandidateCount++
									}
								}
								if namespaceIDCandidateCount > 0 {
									namespaceCapturer, namespaceAvailable := source.registry.(darwinNVMeNamespaceIdentityCaptureInspector)
									if !namespaceAvailable {
										snapshot.Findings = append(snapshot.Findings, Finding{
											Code:     "darwin_apfs_nvme_namespace_capture_unavailable",
											Severity: "blocker",
											Message:  "Se observó un NSID experimental, pero no está disponible el lector de Identify Namespace fijado al provider.",
										})
									} else {
										namespaceCapture, namespaceErr := namespaceCapturer.CaptureNVMeNamespaceIdentityTargets(ctx, uniqueNVMeIdentifyTargets, capture.Observations)
										if errors.Is(namespaceErr, context.Canceled) || errors.Is(namespaceErr, context.DeadlineExceeded) {
											return Snapshot{}, namespaceErr
										}
										if namespaceErr != nil {
											snapshot.Findings = append(snapshot.Findings, Finding{
												Code:     "darwin_apfs_nvme_namespace_capture_failed",
												Severity: "blocker",
												Message:  "Falló la prueba experimental de Identify Namespace para NSID obtenidos del provider IOKit; no se usaron IDs inferidos.",
											})
										} else if namespaceCapture.CandidateCount > 0 || namespaceCapture.NamespaceIDRejectedCount > 0 {
											snapshot.Findings = append(snapshot.Findings, Finding{
												Code:     "darwin_apfs_nvme_namespace_identity_observed",
												Severity: "blocker",
												Message: fmt.Sprintf(
													"Probe experimental Identify Namespace: candidatos dentro del límite NN=%d, observaciones NSID rechazadas por falta de Identify Controller o por exceder NN=%d, lecturas correctas=%d, fallidas=%d, respuestas malformadas=%d, NGUID/EUI disponibles=%d. Solo se consultan NSID observados en IOEmbeddedNVMeBlockDevice con una IOMedia completa única y dentro del rango 1..NN del mismo provider; los bytes crudos se descartan. Este resultado está en scope namespace, no identifica por sí solo el SSD, no prueba cobertura de todos los namespaces ni habilita PhysicalMedia, PhysicalLeaf o rescate.",
													namespaceCapture.CandidateCount, namespaceCapture.NamespaceIDRejectedCount,
													namespaceCapture.ReadSucceededCount, namespaceCapture.ReadFailedCount,
													namespaceCapture.MalformedCount, namespaceCapture.IdentityAvailableCount,
												),
											})
										}
									}
								}
							}
						}
					}

					snapshot.Findings = append(snapshot.Findings, darwinAggregateBackingFindings(
						darwinAggregateBackingEvidence{
							AppleRAIDSetCount:   appleRAIDSetCount,
							AppleLVMGroupCount:  appleLVMGroupCount,
							AppleLVMVolumeCount: appleLVMVolumeCount,
							RAIDRoster:          raidRosterSummary,
						}, "destino APFS",
					)...)
					message = fmt.Sprintf(
						"IOKit enumeró %d Physical Stores APFS e inspeccionó %d grafos read-only: inspecciones completas %d/%d, grafos estructuralmente completos %d/%d, raíces IOMedia válidas %d/%d, Stores con todos los drivers resueltos %d/%d, proyecciones estructurales completas %d/%d (nodos=%d, aristas=%d); drivers resueltos a provider único=%d/%d; candidatos ATA IDENTIFY de disco completo=%d (descubrimiento completo %d/%d); medios únicos por RegistryEntryID de instancia=%d (duplicados de grafo omitidos=%d); captura agregada intentada=%t, completa=%t, lecturas correctas=%d, fallidas=%d, respuestas malformadas=%d, WWN device-scope válidos=%d; nodos capturados=%d, IOMedia=%d, drivers=%d, providers=%d. El WWN se conserva solo como fingerprint interno pseudonimizado: todavía no se promueve a PhysicalMedia ni demuestra por sí solo hardware físico o independencia.",
						len(stores), inspected, inspectionComplete, len(stores), graphComplete, len(stores),
						rootPropertiesValid, len(stores), providersResolved, len(stores), projectedStores, len(stores),
						projectedNodeCount, projectedEdgeCount, resolvedDriverCount, driverCount,
						ataIdentifyTargetCount, ataTargetDiscoveryStores, len(stores),
						len(uniqueATAIdentifyTargets), max(0, len(discoveredATAIdentifyTargets)-len(uniqueATAIdentifyTargets)),
						identityCaptureAttempted, identityCaptureComplete,
						identityCapture.ReadSucceededCount, identityCapture.ReadFailedCount,
						identityCapture.MalformedCount, identityCapture.WWNAvailableCount,
						nodeCount, mediaNodeCount, driverCount, providerCount,
					)
				}
				snapshot.Findings = append(snapshot.Findings, Finding{
					Code:     "darwin_apfs_stores_backing_unresolved",
					Severity: "blocker",
					Message:  message,
				})
			}
		}
	}

	if !strings.EqualFold(mount.Filesystem, "apfs") && snapshot.DestinationLocalBlockFS {
		graphInspector, available := source.registry.(darwinMountedMediaGraphInspector)
		if !available {
			snapshot.Findings = append(snapshot.Findings, Finding{
				Code:     "darwin_destination_media_graph_unavailable",
				Severity: "blocker",
				Message:  "El destino local no-APFS usa un dispositivo de bloque, pero el inspector nativo de su grafo IOKit no está disponible.",
			})
		} else if mountedBSDName, valid := darwinBSDNameFromDevicePath(mount.Source); !valid {
			snapshot.Findings = append(snapshot.Findings, Finding{
				Code:     "darwin_destination_media_name_invalid",
				Severity: "blocker",
				Message:  "La fuente BSD del destino local no-APFS no se pudo validar para inspeccionar su grafo de medios.",
			})
		} else {
			observation, inspectErr := graphInspector.InspectMountedMediaGraph(ctx, mountedBSDName)
			if errors.Is(inspectErr, context.Canceled) || errors.Is(inspectErr, context.DeadlineExceeded) {
				return Snapshot{}, inspectErr
			}
			if inspectErr != nil {
				snapshot.Findings = append(snapshot.Findings, Finding{
					Code:     "darwin_destination_media_graph_unavailable",
					Severity: "blocker",
					Message:  "IOKit no pudo capturar el grafo de medios del volumen destino local no-APFS.",
				})
			} else {
				snapshot.Findings = append(snapshot.Findings, darwinAggregateBackingFindings(
					darwinAggregateBackingEvidence{
						AppleRAIDSetCount:   observation.AppleRAIDSetCount,
						AppleLVMGroupCount:  observation.AppleLVMGroupCount,
						AppleLVMVolumeCount: observation.AppleLVMVolumeCount,
						RAIDRoster:          observation.RAIDRoster,
					}, "destino local no-APFS",
				)...)
				destinationATAIdentityObservations = append(
					destinationATAIdentityObservations, observation.ATAIdentityObservations...,
				)
				destinationNVMeControllerIdentityObservations = append(
					destinationNVMeControllerIdentityObservations, observation.NVMeControllerIdentityObservations...,
				)
				message := fmt.Sprintf(
					"IOKit inspeccionó el grafo del destino local no-APFS: completo=%t, propiedades de IOMedia raíz válidas=%t, Whole=%t, proyección completa=%t (nodos=%d, aristas=%d), candidatos ATA IDENTIFY=%d (descubrimiento completo=%t), captura IDENTIFY intentada=%t, lecturas correctas=%d, fallidas=%d, respuestas malformadas=%d, WWN device-scope válidos=%d. Las observaciones solo permiten detectar coincidencias positivas; no demuestran independencia, inventario físico completo ni ausencia de RAID/filtros.",
					observation.GraphComplete, observation.RootMediaPropertiesValid, observation.RootWholeMedia,
					observation.StorageProjectionComplete, observation.ProjectedNodeCount, observation.ProjectedEdgeCount,
					observation.ATAIdentifyTargetCount, observation.ATAIdentifyTargetDiscoveryComplete,
					observation.ATAIdentityCaptureAttempted, observation.ATAIdentityReadSucceededCount,
					observation.ATAIdentityReadFailedCount, observation.ATAIdentityMalformedCount,
					observation.ATAIdentityWWNAvailableCount,
				)
				if observation.NVMeIdentifyTargetCount > 0 || observation.NVMeControllerIdentityCaptureAttempted {
					snapshot.Findings = append(snapshot.Findings, Finding{
						Code:     "darwin_destination_nvme_controller_identity_observed",
						Severity: "blocker",
						Message: fmt.Sprintf(
							"El grafo del destino local no-APFS encontró %d candidato(s) NVMe; captura de controlador intentada=%t, completa=%t, lecturas=%d, fallidas=%d, malformadas=%d, fingerprints disponibles=%d. No se asigna NSID a BSD media ni se infiere identidad física del SSD.",
							observation.NVMeIdentifyTargetCount, observation.NVMeControllerIdentityCaptureAttempted,
							observation.NVMeControllerIdentityCaptureComplete, observation.NVMeControllerReadSucceededCount,
							observation.NVMeControllerReadFailedCount, observation.NVMeControllerMalformedCount,
							observation.NVMeControllerIdentityAvailableCount,
						),
					})
				}
				snapshot.Findings = append(snapshot.Findings, Finding{
					Code:     "darwin_destination_media_graph_observed",
					Severity: "blocker",
					Message:  message,
				})
			}
		}
	}

	for _, mounted := range mounts {
		if mounted.Source == sourcePath {
			snapshot.SourceMounted = true
			break
		}
		if !strings.HasPrefix(mounted.Source, "/dev/") {
			continue
		}
		mountedRdev, mountedIsBlock, statErr := source.io.StatBlock(mounted.Source)
		if statErr == nil && mountedIsBlock && mountedRdev == sourceRdev {
			snapshot.SourceMounted = true
			break
		}
	}

	if source.registry != nil {
		sourceName, sourceNameOK := darwinBSDNameFromDevicePath(sourcePath)
		if sourceNameOK {
			if graphInspector, supportsSourceGraph := source.registry.(darwinSourceMediaGraphInspector); supportsSourceGraph {
				observation, inspectErr := graphInspector.InspectSourceMediaGraph(ctx, sourceName)
				if errors.Is(inspectErr, context.Canceled) || errors.Is(inspectErr, context.DeadlineExceeded) {
					return Snapshot{}, inspectErr
				}
				if inspectErr != nil {
					snapshot.Findings = append(snapshot.Findings, Finding{
						Code:     "darwin_source_media_graph_unavailable",
						Severity: "blocker",
						Message:  "IOKit no pudo capturar el grafo de medios del dispositivo origen.",
					})
				} else {
					snapshot.Findings = append(snapshot.Findings, darwinAggregateBackingFindings(
						darwinAggregateBackingEvidence{
							AppleRAIDSetCount:   observation.AppleRAIDSetCount,
							AppleLVMGroupCount:  observation.AppleLVMGroupCount,
							AppleLVMVolumeCount: observation.AppleLVMVolumeCount,
							RAIDRoster:          observation.RAIDRoster,
						}, "origen",
					)...)
					message := fmt.Sprintf(
						"IOKit inspeccionó el grafo del origen: completo=%t, propiedades de IOMedia raíz válidas=%t, Whole=%t, capacidad observada=%d bytes, proyección completa=%t (nodos=%d, aristas=%d), drivers resueltos a provider único=%d/%d, candidatos ATA IDENTIFY=%d (descubrimiento completo=%t), candidato ATA de la propia raíz=%t, captura IDENTIFY intentada=%t, lecturas correctas=%d, fallidas=%d, respuestas malformadas=%d, WWN device-scope válidos=%d; candidatos NVMe controller Identify=%d (descubrimiento completo=%t), captura de controlador intentada=%t, controladores observados en el grafo de backing=%d, lecturas correctas=%d, fallidas=%d, malformadas=%d, fingerprints disponibles=%d, mayor límite superior de NSID válidos (NN) observado=%d. No se infiere NSID de BSD media: el fingerprint es controller-scoped, no identidad física del SSD, no se promueve a PhysicalMedia ni demuestra por sí solo hardware físico, exclusividad o independencia.",
						observation.GraphComplete, observation.RootMediaPropertiesValid, observation.RootWholeMedia,
						observation.RootCapacityBytes, observation.StorageProjectionComplete,
						observation.ProjectedNodeCount, observation.ProjectedEdgeCount,
						observation.ResolvedDriverCount, observation.DriverCount,
						observation.ATAIdentifyTargetCount, observation.ATAIdentifyTargetDiscoveryComplete,
						observation.RootATAIdentifyCandidate, observation.ATAIdentityCaptureAttempted,
						observation.ATAIdentityReadSucceededCount, observation.ATAIdentityReadFailedCount,
						observation.ATAIdentityMalformedCount, observation.ATAIdentityWWNAvailableCount,
						observation.NVMeIdentifyTargetCount, observation.NVMeIdentifyTargetDiscoveryComplete,
						observation.NVMeControllerIdentityCaptureAttempted,
						len(observation.NVMeControllerIdentityObservations),
						observation.NVMeControllerReadSucceededCount, observation.NVMeControllerReadFailedCount,
						observation.NVMeControllerMalformedCount, observation.NVMeControllerIdentityAvailableCount,
						nvmeMaximumValidNamespaceID(observation.NVMeControllerIdentityObservations),
					)
					snapshot.Findings = append(snapshot.Findings, Finding{
						Code:     "darwin_source_media_graph_observed",
						Severity: "blocker",
						Message:  message,
					})
					if darwinATAIdentityOverlap(
						observation.RootATAIdentityObservation,
						destinationATAIdentityObservations,
					) {
						snapshot.Findings = append(snapshot.Findings, Finding{
							Code:     "darwin_source_destination_ata_wwn_match",
							Severity: "blocker",
							Message:  "Se observó el mismo WWN ATA device-scope en el origen y en un medio del destino; ambos pueden compartir el mismo disco físico y no debe utilizarse para el rescate.",
						})
					}
					if darwinNVMeControllerOverlapAny(
						observation.NVMeControllerIdentityObservations,
						destinationNVMeControllerIdentityObservations,
					) {
						snapshot.Findings = append(snapshot.Findings, Finding{
							Code:     "darwin_source_destination_nvme_controller_match",
							Severity: "blocker",
							Message:  "Se observó el mismo fingerprint de controlador NVMe en el origen y el destino. Esto no prueba que sea el mismo SSD ni el mismo namespace: el provider no atribuye NSID a cada IOMedia. Mientras no se resuelva esa relación, la independencia física no puede certificarse y el rescate sigue bloqueado.",
						})
					}
				}
			}
		}
		mountedNames := make([]string, 0, len(mounts))
		inputsComplete := sourceNameOK
		for _, mounted := range mounts {
			if !strings.HasPrefix(mounted.Source, "/dev/") {
				continue
			}
			name, ok := darwinBSDNameFromDevicePath(mounted.Source)
			if !ok {
				inputsComplete = false
				continue
			}
			mountedNames = append(mountedNames, name)
		}
		if sourceNameOK && len(mountedNames) > 0 {
			mounted, checkComplete, checkErr := source.registry.SourceMounted(ctx, sourceName, mountedNames)
			if errors.Is(checkErr, context.Canceled) || errors.Is(checkErr, context.DeadlineExceeded) {
				return Snapshot{}, checkErr
			}
			if checkErr != nil {
				snapshot.Findings = append(snapshot.Findings, Finding{
					Code:     "darwin_registry_mount_check_failed",
					Severity: "blocker",
					Message:  "IOKit no pudo completar la relación entre el origen y los dispositivos montados.",
				})
			} else if mounted {
				snapshot.SourceMounted = true
			}
			if !checkComplete || !inputsComplete {
				snapshot.Findings = append(snapshot.Findings, Finding{
					Code:     "darwin_registry_mount_check_incomplete",
					Severity: "blocker",
					Message:  "No se pudo recorrer de forma completa el árbol de padres IOKit de todos los volúmenes montados.",
				})
			}
		} else {
			snapshot.Findings = append(snapshot.Findings, Finding{
				Code:     "darwin_registry_mount_check_incomplete",
				Severity: "blocker",
				Message:  "No hay suficientes nombres BSD de discos para contrastar el origen con los volúmenes montados.",
			})
		}
	}
	return snapshot, nil
}

func darwinBSDNameFromDevicePath(devicePath string) (string, bool) {
	if !strings.HasPrefix(devicePath, "/dev/") || filepath.Clean(devicePath) != devicePath {
		return "", false
	}
	name := strings.TrimPrefix(devicePath, "/dev/")
	if strings.Contains(name, "/") || !validDarwinBSDName(name) {
		return "", false
	}
	return name, true
}

func selectDarwinDestinationMount(mounts []darwinMountInfo, destination string) (darwinMountInfo, bool, bool) {
	var selected darwinMountInfo
	selectedLength := -1
	found := false
	for _, mount := range mounts {
		if !filepath.IsAbs(mount.MountPoint) || mount.MountPoint == "" {
			continue
		}
		mountPoint := filepath.Clean(mount.MountPoint)
		relative, err := filepath.Rel(mountPoint, destination)
		if err != nil || relative == ".." || strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
			continue
		}
		length := len(mountPoint)
		if length > selectedLength {
			selected = mount
			selected.MountPoint = mountPoint
			selectedLength = length
			found = true
			continue
		}
		if length == selectedLength && found &&
			(mount.Source != selected.Source || mount.Filesystem != selected.Filesystem || mount.ReadOnly != selected.ReadOnly) {
			return darwinMountInfo{}, false, true
		}
	}
	return selected, found, false
}

func isDarwinLocalBlockMount(mount darwinMountInfo) bool {
	if !strings.HasPrefix(mount.Source, "/dev/") {
		return false
	}
	switch strings.ToLower(mount.Filesystem) {
	case "apfs", "hfs", "exfat", "msdos", "ntfs":
		return true
	default:
		return false
	}
}
